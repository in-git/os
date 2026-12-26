package fs

import (
	"os-backend/internal/common"
)


import (
	"bufio"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxReadBytes     = 2 << 20
	maxUploadBytes   = 10 << 20
	maxSearchResults = 120
	maxSearchVisits  = 5000
)

type common.ApiError struct {
	Status int
	Msg    string
}

func (e *common.ApiError) Error() string { return e.Msg }

func common.NewAPIError(status int, msg string) *common.ApiError { return &common.ApiError{Status: status, Msg: msg} }

type FileEntry struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Type       string `json:"type"`
	Size       int64  `json:"size"`
	ModifiedAt string `json:"modifiedAt"`
	CreatedAt  string `json:"createdAt"`
	Mode       string `json:"mode"`
	Owner      string `json:"owner"`
	Group      string `json:"group"`
	Ext        string `json:"ext"`
}

type ListResponse struct {
	Path    string      `json:"path"`
	Entries []FileEntry `json:"entries"`
}

type ReadResponse struct {
	Path       string `json:"path"`
	Name       string `json:"name"`
	Content    string `json:"content"`
	Size       int64  `json:"size"`
	ModifiedAt string `json:"modifiedAt"`
	Encoding   string `json:"encoding"`
}

type WriteResponse struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	ModifiedAt string `json:"modifiedAt"`
}

type EntriesResponse struct {
	Entries []FileEntry `json:"entries"`
}

type DeleteResponse struct {
	Deleted []string `json:"deleted"`
}

type UploadFile struct {
	Name          string `json:"name"`
	ContentBase64 string `json:"contentBase64"`
}

type DownloadInfo struct {
	RealPath string
	FileName string
	Size     int64
}

var (
	idMapsOnce sync.Once
	uidNames   map[string]string
	gidNames   map[string]string
)

func loadIDMaps() {
	uidNames = map[string]string{}
	gidNames = map[string]string{}
	if f, err := os.Open("/etc/passwd"); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			parts := strings.Split(sc.Text(), ":")
			if len(parts) >= 3 {
				uidNames[parts[2]] = parts[0]
			}
		}
	}
	if f, err := os.Open("/etc/group"); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			parts := strings.Split(sc.Text(), ":")
			if len(parts) >= 3 {
				gidNames[parts[2]] = parts[0]
			}
		}
	}
}

func common.NormalizeVirtualPath(input string) string {
	s := strings.ReplaceAll(input, "\\", "/")
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	return path.Clean(s)
}

func common.IsValidEntryName(name string) bool {
	if name == "" || name == "." || name == ".." || len(name) > 255 {
		return false
	}
	return !strings.ContainsAny(name, "/\\\x00")
}

type FsService struct {
	Root        string
	rootMounted bool
	modes       *modeStore
}

func NewFsService(root string) *FsService {
	if root == "" {
		root = "/"
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	rootMounted := filepath.Dir(root) == root
	var modes *modeStore
	if !rootMounted {
		modes = newModeStore(root)
	}
	return &FsService{Root: root, rootMounted: rootMounted, modes: modes}
}

func (s *FsService) resolveSafePath(v string) (string, string, error) {
	vp := common.NormalizeVirtualPath(v)
	real := filepath.Join(s.Root, strings.TrimPrefix(vp, "/"))
	if real != s.Root && !strings.HasPrefix(real, s.Root+string(os.PathSeparator)) {
		return "", "", common.NewAPIError(400, "路径超出允许范围")
	}
	return vp, real, nil
}

func (s *FsService) assertWithinRoot(real string) error {
	if s.rootMounted {
		return nil
	}
	cur := real
	var suffix []string
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			combined := resolved
			for i := len(suffix) - 1; i >= 0; i-- {
				combined = filepath.Join(combined, suffix[i])
			}
			if combined != s.Root && !strings.HasPrefix(combined, s.Root+string(os.PathSeparator)) {
				return common.NewAPIError(400, "路径超出允许范围")
			}
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return common.NewAPIError(400, "路径超出允许范围")
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}

func (s *FsService) assertWritable(vp string) error {
	if !s.rootMounted {
		return nil
	}
	if vp == "/" {
		return common.NewAPIError(403, "根目录禁止修改")
	}
	for _, p := range []string{"/proc", "/sys", "/dev"} {
		if vp == p || strings.HasPrefix(vp, p+"/") {
			return common.NewAPIError(403, "系统目录禁止修改")
		}
	}
	return nil
}

func isProtectedSearchPath(vp string) bool {
	return vp == "/" || vp == "/proc" || vp == "/sys" || vp == "/dev"
}

func (s *FsService) buildEntryInfo(vp, real, name string) (FileEntry, error) {
	info, err := os.Lstat(real)
	if err != nil {
		return FileEntry{}, err
	}
	entryType := "file"
	if info.IsDir() {
		entryType = "directory"
	} else if info.Mode()&os.ModeSymlink != 0 {
		entryType = "symlink"
	}
	owner, group := "dev", "dev"
	ctime := info.ModTime()
	if s.rootMounted {
		uid, gid, metaTime := fileStatMeta(info)
		ctime = metaTime
		idMapsOnce.Do(loadIDMaps)
		if name := uidNames[uid]; name != "" {
			owner = name
		} else {
			owner = uid
		}
		if name := gidNames[gid]; name != "" {
			group = name
		} else {
			group = gid
		}
	}
	size := info.Size()
	if entryType == "directory" {
		size = 0
	}
	ext := ""
	if entryType == "file" {
		ext = strings.ToLower(path.Ext(name))
	}
	mode := fmt.Sprintf("%03o", info.Mode().Perm())
	if !s.rootMounted {
		if stored, ok := s.modes.get(vp); ok {
			mode = stored
		} else if entryType == "directory" {
			mode = "755"
		} else {
			mode = "644"
		}
	}
	return FileEntry{
		Name:       name,
		Path:       vp,
		Type:       entryType,
		Size:       size,
		ModifiedAt: info.ModTime().UTC().Format(time.RFC3339Nano),
		CreatedAt:  ctime.UTC().Format(time.RFC3339Nano),
		Mode:       mode,
		Owner:      owner,
		Group:      group,
		Ext:        ext,
	}, nil
}

func (s *FsService) requireDirectory(real string) error {
	info, err := os.Stat(real)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return common.NewAPIError(400, "目标路径不是目录")
	}
	return nil
}

func (s *FsService) List(dirPath string) (ListResponse, error) {
	vp, real, err := s.resolveSafePath(dirPath)
	if err != nil {
		return ListResponse{}, err
	}
	if err := s.requireDirectory(real); err != nil {
		return ListResponse{}, err
	}
	names, err := os.ReadDir(real)
	if err != nil {
		return ListResponse{}, err
	}
	entries := make([]FileEntry, 0, len(names))
	for _, d := range names {
		if !s.rootMounted && isHiddenMeta(d.Name()) {
			continue
		}
		childV := path.Join(vp, d.Name())
		entry, err := s.buildEntryInfo(childV, filepath.Join(real, d.Name()), d.Name())
		if err != nil {
			continue
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		ai, aj := entries[i].Type == "directory", entries[j].Type == "directory"
		if ai != aj {
			return ai
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	return ListResponse{Path: vp, Entries: entries}, nil
}

func (s *FsService) Stat(target string) (FileEntry, error) {
	vp, real, err := s.resolveSafePath(target)
	if err != nil {
		return FileEntry{}, err
	}
	if err := s.assertWithinRoot(real); err != nil {
		return FileEntry{}, err
	}
	return s.buildEntryInfo(vp, real, path.Base(vp))
}

func (s *FsService) Read(filePath string) (ReadResponse, error) {
	vp, real, err := s.resolveSafePath(filePath)
	if err != nil {
		return ReadResponse{}, err
	}
	if err := s.assertWithinRoot(real); err != nil {
		return ReadResponse{}, err
	}
	info, err := os.Stat(real)
	if err != nil {
		return ReadResponse{}, err
	}
	if info.IsDir() {
		return ReadResponse{}, common.NewAPIError(400, "目标为目录，无法作为文本读取")
	}
	if info.Size() > maxReadBytes {
		return ReadResponse{}, common.NewAPIError(413, "文件超过 2 MB，暂不支持直接编辑")
	}
	data, err := os.ReadFile(real)
	if err != nil {
		return ReadResponse{}, err
	}
	return ReadResponse{
		Path:       vp,
		Name:       path.Base(vp),
		Content:    string(data),
		Size:       info.Size(),
		ModifiedAt: info.ModTime().UTC().Format(time.RFC3339Nano),
		Encoding:   "utf-8",
	}, nil
}

func (s *FsService) Write(target, content string) (WriteResponse, error) {
	vp, real, err := s.resolveSafePath(target)
	if err != nil {
		return WriteResponse{}, err
	}
	if err := s.assertWritable(vp); err != nil {
		return WriteResponse{}, err
	}
	if err := s.assertWithinRoot(real); err != nil {
		return WriteResponse{}, err
	}
	if err := s.requireDirectory(filepath.Dir(real)); err != nil {
		return WriteResponse{}, err
	}
	if err := os.WriteFile(real, []byte(content), 0o644); err != nil {
		return WriteResponse{}, err
	}
	info, err := os.Stat(real)
	if err != nil {
		return WriteResponse{}, err
	}
	return WriteResponse{
		Path:       vp,
		Size:       info.Size(),
		ModifiedAt: info.ModTime().UTC().Format(time.RFC3339Nano),
	}, nil
}

func (s *FsService) Mkdir(parent, name string) (FileEntry, error) {
	if !common.IsValidEntryName(name) {
		return FileEntry{}, common.NewAPIError(400, "目录名称无效")
	}
	parentV, parentReal, err := s.resolveSafePath(parent)
	if err != nil {
		return FileEntry{}, err
	}
	if err := s.requireDirectory(parentReal); err != nil {
		return FileEntry{}, err
	}
	vp, real, err := s.resolveSafePath(path.Join(parentV, name))
	if err != nil {
		return FileEntry{}, err
	}
	if err := s.assertWritable(vp); err != nil {
		return FileEntry{}, err
	}
	if err := s.assertWithinRoot(real); err != nil {
		return FileEntry{}, err
	}
	if err := os.Mkdir(real, 0o755); err != nil {
		if os.IsExist(err) {
			return FileEntry{}, common.NewAPIError(409, "同名文件或目录已存在")
		}
		return FileEntry{}, err
	}
	return s.buildEntryInfo(vp, real, name)
}

func (s *FsService) Touch(parent, name, content string) (FileEntry, error) {
	if !common.IsValidEntryName(name) {
		return FileEntry{}, common.NewAPIError(400, "文件名称无效")
	}
	parentV, parentReal, err := s.resolveSafePath(parent)
	if err != nil {
		return FileEntry{}, err
	}
	if err := s.requireDirectory(parentReal); err != nil {
		return FileEntry{}, err
	}
	vp, real, err := s.resolveSafePath(path.Join(parentV, name))
	if err != nil {
		return FileEntry{}, err
	}
	if err := s.assertWritable(vp); err != nil {
		return FileEntry{}, err
	}
	if err := s.assertWithinRoot(real); err != nil {
		return FileEntry{}, err
	}
	f, err := os.OpenFile(real, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return FileEntry{}, common.NewAPIError(409, "同名文件或目录已存在")
		}
		return FileEntry{}, err
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return FileEntry{}, err
	}
	if err := f.Close(); err != nil {
		return FileEntry{}, err
	}
	return s.buildEntryInfo(vp, real, name)
}

func (s *FsService) Rename(target, newName string) (FileEntry, error) {
	if !common.IsValidEntryName(newName) {
		return FileEntry{}, common.NewAPIError(400, "名称无效")
	}
	srcV, srcReal, err := s.resolveSafePath(target)
	if err != nil {
		return FileEntry{}, err
	}
	if srcV == "/" {
		return FileEntry{}, common.NewAPIError(400, "根目录无法重命名")
	}
	if err := s.assertWritable(srcV); err != nil {
		return FileEntry{}, err
	}
	if err := s.assertWithinRoot(srcReal); err != nil {
		return FileEntry{}, err
	}
	dstV, dstReal, err := s.resolveSafePath(path.Join(path.Dir(srcV), newName))
	if err != nil {
		return FileEntry{}, err
	}
	if err := s.assertWritable(dstV); err != nil {
		return FileEntry{}, err
	}
	if err := s.assertWithinRoot(dstReal); err != nil {
		return FileEntry{}, err
	}
	if dstReal != srcReal {
		if _, err := os.Lstat(dstReal); err == nil {
			return FileEntry{}, common.NewAPIError(409, "目标名称已存在")
		} else if !os.IsNotExist(err) {
			return FileEntry{}, err
		}
	}
	if err := os.Rename(srcReal, dstReal); err != nil {
		return FileEntry{}, err
	}
	s.modes.move(srcV, dstV)
	return s.buildEntryInfo(dstV, dstReal, newName)
}

func (s *FsService) uniqueDest(dirV, dirReal, base string) (string, string, error) {
	candidate := base
	dstReal := filepath.Join(dirReal, candidate)
	for counter := 1; ; counter++ {
		if err := s.assertWithinRoot(dstReal); err != nil {
			return "", "", err
		}
		if _, err := os.Lstat(dstReal); os.IsNotExist(err) {
			return candidate, dstReal, nil
		} else if err != nil {
			return "", "", err
		}
		ext := path.Ext(base)
		stem := base
		if ext != "" {
			stem = base[:len(base)-len(ext)]
		}
		suffix := ""
		if counter > 1 {
			suffix = strconv.Itoa(counter)
		}
		candidate = stem + "-副本" + suffix + ext
		dstReal = filepath.Join(dirReal, candidate)
	}
}

func copyPath(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(target, dst)
	}
	if info.IsDir() {
		if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyPath(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
		return os.Chtimes(dst, info.ModTime(), info.ModTime())
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		in.Close()
		return err
	}
	_, copyErr := io.Copy(out, in)
	in.Close()
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

func (s *FsService) Copy(sources []string, targetDir string) (EntriesResponse, error) {
	dstV, dstReal, err := s.resolveSafePath(targetDir)
	if err != nil {
		return EntriesResponse{}, err
	}
	if err := s.requireDirectory(dstReal); err != nil {
		return EntriesResponse{}, err
	}
	if err := s.assertWithinRoot(dstReal); err != nil {
		return EntriesResponse{}, err
	}
	entries := make([]FileEntry, 0, len(sources))
	for _, srcPath := range sources {
		srcV, srcReal, err := s.resolveSafePath(srcPath)
		if err != nil {
			return EntriesResponse{}, err
		}
		if srcV == "/" {
			return EntriesResponse{}, common.NewAPIError(400, "无法复制根目录")
		}
		if err := s.assertWithinRoot(srcReal); err != nil {
			return EntriesResponse{}, err
		}
		if dstV == srcV || strings.HasPrefix(dstV, srcV+"/") {
			return EntriesResponse{}, common.NewAPIError(400, "不能将目录复制到其自身子目录")
		}
		name, dst, err := s.uniqueDest(dstV, dstReal, path.Base(srcV))
		if err != nil {
			return EntriesResponse{}, err
		}
		if err := copyPath(srcReal, dst); err != nil {
			return EntriesResponse{}, err
		}
		s.modes.copyDir(srcV, path.Join(dstV, name))
		entry, err := s.buildEntryInfo(path.Join(dstV, name), dst, name)
		if err != nil {
			return EntriesResponse{}, err
		}
		entries = append(entries, entry)
	}
	return EntriesResponse{Entries: entries}, nil
}

func (s *FsService) Move(sources []string, targetDir string) (EntriesResponse, error) {
	dstV, dstReal, err := s.resolveSafePath(targetDir)
	if err != nil {
		return EntriesResponse{}, err
	}
	if err := s.requireDirectory(dstReal); err != nil {
		return EntriesResponse{}, err
	}
	if err := s.assertWithinRoot(dstReal); err != nil {
		return EntriesResponse{}, err
	}
	entries := make([]FileEntry, 0, len(sources))
	for _, srcPath := range sources {
		srcV, srcReal, err := s.resolveSafePath(srcPath)
		if err != nil {
			return EntriesResponse{}, err
		}
		if srcV == "/" {
			return EntriesResponse{}, common.NewAPIError(400, "无法移动根目录")
		}
		if err := s.assertWritable(srcV); err != nil {
			return EntriesResponse{}, err
		}
		if err := s.assertWithinRoot(srcReal); err != nil {
			return EntriesResponse{}, err
		}
		if dstV == srcV || strings.HasPrefix(dstV, srcV+"/") {
			return EntriesResponse{}, common.NewAPIError(400, "不能将目录移动到其自身子目录")
		}
		base := path.Base(srcV)
		dstVItem := path.Join(dstV, base)
		dstRealItem := filepath.Join(dstReal, base)
		if err := s.assertWritable(dstVItem); err != nil {
			return EntriesResponse{}, err
		}
		if err := s.assertWithinRoot(dstRealItem); err != nil {
			return EntriesResponse{}, err
		}
		if srcReal == dstReal {
			continue
		}
		if _, err := os.Lstat(dstRealItem); err == nil {
			return EntriesResponse{}, common.NewAPIError(409, "目标已存在: "+base)
		} else if !os.IsNotExist(err) {
			return EntriesResponse{}, err
		}
		if err := os.Rename(srcReal, dstRealItem); err != nil {
			if !common.IsCrossDevice(err) {
				return EntriesResponse{}, err
			}
			if err := copyPath(srcReal, dstRealItem); err != nil {
				return EntriesResponse{}, err
			}
			if err := os.RemoveAll(srcReal); err != nil {
				return EntriesResponse{}, err
			}
		}
		s.modes.move(srcV, dstVItem)
		entry, err := s.buildEntryInfo(dstVItem, dstRealItem, base)
		if err != nil {
			return EntriesResponse{}, err
		}
		entries = append(entries, entry)
	}
	return EntriesResponse{Entries: entries}, nil
}

func (s *FsService) Remove(paths []string) (DeleteResponse, error) {
	if len(paths) == 0 {
		return DeleteResponse{}, common.NewAPIError(400, "缺少目标路径")
	}
	deleted := make([]string, 0, len(paths))
	for _, p := range paths {
		vp, real, err := s.resolveSafePath(p)
		if err != nil {
			return DeleteResponse{}, err
		}
		if vp == "/" {
			return DeleteResponse{}, common.NewAPIError(403, "根目录禁止删除")
		}
		if err := s.assertWritable(vp); err != nil {
			return DeleteResponse{}, err
		}
		if err := s.assertWithinRoot(real); err != nil {
			return DeleteResponse{}, err
		}
		if err := os.RemoveAll(real); err != nil {
			return DeleteResponse{}, err
		}
		s.modes.remove(vp)
		deleted = append(deleted, vp)
	}
	return DeleteResponse{Deleted: deleted}, nil
}

func (s *FsService) Chmod(target, mode string) (FileEntry, error) {
	if len(mode) < 3 || len(mode) > 4 {
		return FileEntry{}, common.NewAPIError(400, "权限格式无效")
	}
	for _, c := range mode {
		if c < '0' || c > '7' {
			return FileEntry{}, common.NewAPIError(400, "权限格式无效")
		}
	}
	vp, real, err := s.resolveSafePath(target)
	if err != nil {
		return FileEntry{}, err
	}
	if err := s.assertWritable(vp); err != nil {
		return FileEntry{}, err
	}
	if err := s.assertWithinRoot(real); err != nil {
		return FileEntry{}, err
	}
	if !s.rootMounted {
		if _, err := os.Lstat(real); err != nil {
			return FileEntry{}, err
		}
		s.modes.set(vp, mode)
	} else {
		parsed, err := strconv.ParseUint(mode, 8, 32)
		if err != nil {
			return FileEntry{}, common.NewAPIError(400, "权限格式无效")
		}
		if err := os.Chmod(real, os.FileMode(parsed)); err != nil {
			return FileEntry{}, err
		}
	}
	return s.buildEntryInfo(vp, real, path.Base(vp))
}

func (s *FsService) Search(dirPath, query string) (EntriesResponse, error) {
	vp, real, err := s.resolveSafePath(dirPath)
	if err != nil {
		return EntriesResponse{}, err
	}
	if err := s.requireDirectory(real); err != nil {
		return EntriesResponse{}, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return EntriesResponse{Entries: []FileEntry{}}, nil
	}
	results := make([]FileEntry, 0)
	visits := 0
	var walk func(curReal, curV string)
	walk = func(curReal, curV string) {
		if len(results) >= maxSearchResults || visits >= maxSearchVisits {
			return
		}
		entries, err := os.ReadDir(curReal)
		if err != nil {
			return
		}
		for _, e := range entries {
			visits++
			if len(results) >= maxSearchResults || visits >= maxSearchVisits {
				return
			}
			if !s.rootMounted && isHiddenMeta(e.Name()) {
				continue
			}
			childV := path.Join(curV, e.Name())
			childReal := filepath.Join(curReal, e.Name())
			if s.rootMounted && isProtectedSearchPath(childV) {
				continue
			}
			if strings.Contains(strings.ToLower(e.Name()), q) {
				if entry, err := s.buildEntryInfo(childV, childReal, e.Name()); err == nil {
					results = append(results, entry)
				}
				if len(results) >= maxSearchResults {
					return
				}
			}
			if e.IsDir() {
				walk(childReal, childV)
			}
		}
	}
	walk(real, vp)
	return EntriesResponse{Entries: results}, nil
}

func (s *FsService) Download(target string) (DownloadInfo, error) {
	vp, real, err := s.resolveSafePath(target)
	if err != nil {
		return DownloadInfo{}, err
	}
	if err := s.assertWithinRoot(real); err != nil {
		return DownloadInfo{}, err
	}
	info, err := os.Stat(real)
	if err != nil {
		return DownloadInfo{}, err
	}
	if info.IsDir() {
		return DownloadInfo{}, common.NewAPIError(400, "不支持直接下载目录")
	}
	return DownloadInfo{RealPath: real, FileName: path.Base(vp), Size: info.Size()}, nil
}

func (s *FsService) Upload(parent string, files []UploadFile) (EntriesResponse, error) {
	dirV, dirReal, err := s.resolveSafePath(parent)
	if err != nil {
		return EntriesResponse{}, err
	}
	if err := s.requireDirectory(dirReal); err != nil {
		return EntriesResponse{}, err
	}
	if err := s.assertWithinRoot(dirReal); err != nil {
		return EntriesResponse{}, err
	}
	entries := make([]FileEntry, 0, len(files))
	for _, f := range files {
		if !common.IsValidEntryName(f.Name) {
			continue
		}
		buf, err := base64.StdEncoding.DecodeString(f.ContentBase64)
		if err != nil {
			return EntriesResponse{}, common.NewAPIError(400, "文件内容 Base64 格式无效")
		}
		if len(buf) > maxUploadBytes {
			return EntriesResponse{}, common.NewAPIError(413, f.Name+" 超过 10 MB 限制")
		}
		vp, real, err := s.resolveSafePath(path.Join(dirV, f.Name))
		if err != nil {
			return EntriesResponse{}, err
		}
		if err := s.assertWritable(vp); err != nil {
			return EntriesResponse{}, err
		}
		if err := s.assertWithinRoot(real); err != nil {
			return EntriesResponse{}, err
		}
		if err := os.WriteFile(real, buf, 0o644); err != nil {
			return EntriesResponse{}, err
		}
		entry, err := s.buildEntryInfo(vp, real, f.Name)
		if err != nil {
			return EntriesResponse{}, err
		}
		entries = append(entries, entry)
	}
	return EntriesResponse{Entries: entries}, nil
}
