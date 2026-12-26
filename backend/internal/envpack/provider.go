package envpack

import "context"

type Provider interface {
	Name() string
	Host() string
	Apply(ctx context.Context, pkg Package, action string, log func(string)) error
	Status(ctx context.Context, pkg Package) (string, error)
	Config(ctx context.Context, pkg Package) (string, error)
	SaveConfig(ctx context.Context, pkg Package, content string) error
	Close() error
}
