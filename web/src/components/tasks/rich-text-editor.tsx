"use client";

import { EditorContent, useEditor, useEditorState } from "@tiptap/react";
import StarterKit from "@tiptap/starter-kit";
import { Placeholder } from "@tiptap/extensions";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import {
  faBold,
  faCode,
  faHeading,
  faItalic,
  faLink,
  faListOl,
  faListUl,
  faQuoteRight,
  faRotateLeft,
  faRotateRight,
  faStrikethrough,
  faUnderline,
  type IconDefinition,
} from "@fortawesome/free-solid-svg-icons";

type RichTextEditorProps = {
  // The initial HTML; later changes to it are ignored.
  initialValue: string;
  onChange: (html: string) => void;
  editable?: boolean;
  placeholder?: string;
};

const allowedLink = /^(https?:\/\/|mailto:)/i;

/**
 * RichTextEditor edits a task description as HTML. It produces only the
 * formatting the API keeps (see SanitizeDescription in the Go service), so
 * what users see here is what is saved.
 */
export default function RichTextEditor({
  initialValue,
  onChange,
  editable = true,
  placeholder = "Add a description…",
}: RichTextEditorProps) {
  const editor = useEditor({
    // Rendering waits for the client, so server HTML and the first client
    // render match.
    immediatelyRender: false,
    editable,
    extensions: [
      StarterKit.configure({
        heading: { levels: [2, 3] },
        link: {
          openOnClick: !editable,
          autolink: true,
          defaultProtocol: "https",
          protocols: ["http", "https", "mailto"],
        },
      }),
      Placeholder.configure({ placeholder }),
    ],
    content: initialValue,
    onUpdate: ({ editor }) => onChange(editor.getHTML()),
  });

  const state = useEditorState({
    editor,
    selector: ({ editor }) =>
      editor
        ? {
            bold: editor.isActive("bold"),
            italic: editor.isActive("italic"),
            underline: editor.isActive("underline"),
            strike: editor.isActive("strike"),
            heading: editor.isActive("heading", { level: 2 }),
            bulletList: editor.isActive("bulletList"),
            orderedList: editor.isActive("orderedList"),
            blockquote: editor.isActive("blockquote"),
            codeBlock: editor.isActive("codeBlock"),
            link: editor.isActive("link"),
            canUndo: editor.can().undo(),
            canRedo: editor.can().redo(),
          }
        : null,
  });

  function setLink() {
    if (!editor) return;
    if (editor.isActive("link")) {
      editor.chain().focus().unsetLink().run();
      return;
    }

    const url = window.prompt("Link URL (https://… or mailto:…)")?.trim();
    if (!url) return;
    if (!allowedLink.test(url)) {
      window.alert("Only http, https and mailto links are allowed.");
      return;
    }
    editor.chain().focus().extendMarkRange("link").setLink({ href: url }).run();
  }

  const buttons: {
    label: string;
    icon: IconDefinition;
    active?: boolean;
    disabled?: boolean;
    run: () => void;
  }[] = editor && state
    ? [
        { label: "Bold", icon: faBold, active: state.bold, run: () => editor.chain().focus().toggleBold().run() },
        { label: "Italic", icon: faItalic, active: state.italic, run: () => editor.chain().focus().toggleItalic().run() },
        { label: "Underline", icon: faUnderline, active: state.underline, run: () => editor.chain().focus().toggleUnderline().run() },
        { label: "Strikethrough", icon: faStrikethrough, active: state.strike, run: () => editor.chain().focus().toggleStrike().run() },
        { label: "Heading", icon: faHeading, active: state.heading, run: () => editor.chain().focus().toggleHeading({ level: 2 }).run() },
        { label: "Bulleted list", icon: faListUl, active: state.bulletList, run: () => editor.chain().focus().toggleBulletList().run() },
        { label: "Numbered list", icon: faListOl, active: state.orderedList, run: () => editor.chain().focus().toggleOrderedList().run() },
        { label: "Quote", icon: faQuoteRight, active: state.blockquote, run: () => editor.chain().focus().toggleBlockquote().run() },
        { label: "Code block", icon: faCode, active: state.codeBlock, run: () => editor.chain().focus().toggleCodeBlock().run() },
        { label: state.link ? "Remove link" : "Link", icon: faLink, active: state.link, run: setLink },
        { label: "Undo", icon: faRotateLeft, disabled: !state.canUndo, run: () => editor.chain().focus().undo().run() },
        { label: "Redo", icon: faRotateRight, disabled: !state.canRedo, run: () => editor.chain().focus().redo().run() },
      ]
    : [];

  return (
    <div className={`rich-editor${editable ? "" : " is-readonly"}`}>
      {editable && (
        <div className="rich-editor-toolbar" role="toolbar" aria-label="Formatting">
          {buttons.map((button) => (
            <button
              key={button.label}
              type="button"
              className={button.active ? "is-active" : undefined}
              onClick={button.run}
              disabled={button.disabled}
              aria-label={button.label}
              aria-pressed={button.active}
              title={button.label}
            >
              <FontAwesomeIcon icon={button.icon} />
            </button>
          ))}
        </div>
      )}
      <EditorContent editor={editor} className="rich-editor-content" />
    </div>
  );
}
