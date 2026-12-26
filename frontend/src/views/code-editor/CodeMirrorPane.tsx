import { useEffect, useRef } from 'react';
import { Compartment, EditorState, type Extension } from '@codemirror/state';
import { EditorView, keymap } from '@codemirror/view';
import { basicSetup } from 'codemirror';
import { defaultKeymap, indentWithTab } from '@codemirror/commands';
import { openSearchPanel } from '@codemirror/search';
import { oneDark } from '@codemirror/theme-one-dark';
import { javascript } from '@codemirror/lang-javascript';
import { python } from '@codemirror/lang-python';
import { json } from '@codemirror/lang-json';
import { html } from '@codemirror/lang-html';
import { css } from '@codemirror/lang-css';
import { markdown } from '@codemirror/lang-markdown';
import { sql } from '@codemirror/lang-sql';
import { xml } from '@codemirror/lang-xml';
import { yaml } from '@codemirror/lang-yaml';
import type { CodeLanguage } from '../../utils/file';
import type { ThemeMode } from '../../types/os';

export interface CodeMirrorPaneProps {
  docKey: string;
  value: string;
  language: CodeLanguage;
  theme: ThemeMode;
  wordWrap: boolean;
  fontSize: number;
  onChange: (next: string) => void;
  onSave: () => void;
  onCursorChange: (line: number, col: number) => void;
}

function getLanguageExtension(lang: CodeLanguage): Extension {
  switch (lang) {
    case 'typescript':
      return javascript({ typescript: true, jsx: true });
    case 'javascript':
      return javascript({ jsx: true });
    case 'python':
      return python();
    case 'json':
      return json();
    case 'html':
      return html();
    case 'css':
      return css();
    case 'markdown':
      return markdown();
    case 'sql':
      return sql();
    case 'xml':
      return xml();
    case 'yaml':
      return yaml();
    case 'plain':
    default:
      return [];
  }
}

export function CodeMirrorPane({
  docKey,
  value,
  language,
  theme,
  wordWrap,
  fontSize,
  onChange,
  onSave,
  onCursorChange,
}: CodeMirrorPaneProps) {
  const hostRef = useRef<HTMLDivElement>(null);
  const viewRef = useRef<EditorView | null>(null);
  const callbacksRef = useRef({ onChange, onSave, onCursorChange });
  callbacksRef.current = { onChange, onSave, onCursorChange };

  const compartmentsRef = useRef({
    lang: new Compartment(),
    theme: new Compartment(),
    wrap: new Compartment(),
    size: new Compartment(),
  });

  // Mount / reset editor whenever active tab docKey changes
  useEffect(() => {
    const parent = hostRef.current;
    if (!parent) return;

    const comps = compartmentsRef.current;
    const baseTheme = EditorView.theme({
      '&': { height: '100%' },
      '.cm-scroller': { fontFamily: 'var(--font-mono)' },
      '.cm-gutters': {
        borderRight: '1px solid rgba(148, 163, 184, 0.2)',
      },
    });

    const state = EditorState.create({
      doc: value,
      extensions: [
        basicSetup,
        baseTheme,
        keymap.of([
          indentWithTab,
          ...defaultKeymap,
          {
            key: 'Mod-s',
            preventDefault: true,
            run: () => {
              callbacksRef.current.onSave();
              return true;
            },
          },
          {
            key: 'Mod-f',
            preventDefault: true,
            run: (view) => openSearchPanel(view),
          },
        ]),
        comps.lang.of(getLanguageExtension(language)),
        comps.theme.of(theme === 'dark' ? oneDark : []),
        comps.wrap.of(wordWrap ? EditorView.lineWrapping : []),
        comps.size.of(EditorView.theme({ '&': { fontSize: `${fontSize}px` } })),
        EditorView.updateListener.of((update) => {
          if (update.docChanged) {
            callbacksRef.current.onChange(update.state.doc.toString());
          }
          if (update.selectionSet || update.docChanged) {
            const head = update.state.selection.main.head;
            const line = update.state.doc.lineAt(head);
            callbacksRef.current.onCursorChange(line.number, head - line.from + 1);
          }
        }),
      ],
    });

    const view = new EditorView({ state, parent });
    viewRef.current = view;
    callbacksRef.current.onCursorChange(1, 1);

    return () => {
      view.destroy();
      viewRef.current = null;
    };
    // Intentionally recreate only on docKey change
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [docKey]);

  // Dynamic reconfiguration without resetting cursor/undo history
  useEffect(() => {
    viewRef.current?.dispatch({
      effects: compartmentsRef.current.lang.reconfigure(getLanguageExtension(language)),
    });
  }, [language]);

  useEffect(() => {
    viewRef.current?.dispatch({
      effects: compartmentsRef.current.theme.reconfigure(theme === 'dark' ? oneDark : []),
    });
  }, [theme]);

  useEffect(() => {
    viewRef.current?.dispatch({
      effects: compartmentsRef.current.wrap.reconfigure(wordWrap ? EditorView.lineWrapping : []),
    });
  }, [wordWrap]);

  useEffect(() => {
    viewRef.current?.dispatch({
      effects: compartmentsRef.current.size.reconfigure(
        EditorView.theme({ '&': { fontSize: `${fontSize}px` } })
      ),
    });
  }, [fontSize]);

  return (
    <div
      ref={hostRef}
      data-testid="code-editor-surface"
      className="h-full w-full overflow-hidden bg-white dark:bg-[#282c34]"
    />
  );
}
