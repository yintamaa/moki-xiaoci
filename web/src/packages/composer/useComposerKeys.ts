import { useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";
import { historyKey, lineEdit, recall, type Recall } from "./history";

// A soft wrap is a line too. Mirror the text only for vertical navigation
// when an actual layout is available. A textarea has no public caret rect.
function atEdge(box: HTMLTextAreaElement, up: boolean) {
  const pos = box.selectionStart;
  const part = up ? box.value.slice(0, pos) : box.value.slice(pos);
  if (!part) return true;
  if (part.includes("\n")) return false;
  if (!box.clientWidth || box.wrap === "off") return true;
  const style = getComputedStyle(box);
  const mirror = box.ownerDocument.createElement("div");
  Object.assign(mirror.style, {
    position: "fixed", visibility: "hidden", pointerEvents: "none", top: "0", left: "0",
    width: box.clientWidth + "px", boxSizing: "border-box", padding: style.padding,
    fontFamily: style.fontFamily, fontSize: style.fontSize, fontWeight: style.fontWeight, fontStyle: style.fontStyle,
    letterSpacing: style.letterSpacing, wordSpacing: style.wordSpacing,
    lineHeight: style.lineHeight, whiteSpace: "pre-wrap", wordBreak: style.wordBreak,
    overflowWrap: "break-word", tabSize: style.tabSize,
  });
  const node = mirror.appendChild(box.ownerDocument.createTextNode(box.value + "\u200b"));
  box.ownerDocument.body.appendChild(mirror);
  try {
    const range = box.ownerDocument.createRange();
    const top = (offset: number) => {
      range.setStart(node, offset);
      range.collapse(true);
      return range.getBoundingClientRect().top;
    };
    return Math.abs(top(pos) - top(up ? 0 : box.value.length)) < 1;
  } finally { mirror.remove(); }
}

function replace(box: HTMLTextAreaElement, from: number, to: number, insert: string) {
  if (from === to && !insert) return;
  box.setSelectionRange(from, to);
  const doc = box.ownerDocument;
  // Native editing keeps the browser undo stack and the host's input events.
  if (doc.activeElement === box && doc.execCommand?.(insert ? "insertText" : "delete", false, insert)) return;
  box.setRangeText(insert, from, to, "end");
  box.dispatchEvent(new Event("input", { bubbles: true }));
}

type Source = { text: string };
type Preview = { scope: string; draft: Source; cursor: Recall; scrollTop: number };

// Browsing never writes to the draft store. The host uses text for both the
// rendered value and explicit sends, and writes edits via its normal onChange.
export function useComposerKeys(scope: string, draft: Source, messages?: readonly string[],
  { locked, onRecall }: { locked?: boolean; onRecall?: () => void } = {}) {
  const [preview, setPreview] = useState<Preview>();
  const killed = useRef("");
  const position = useRef<{ box: HTMLTextAreaElement; caret: number; scrollTop?: number }>();
  const cursor = messages && !locked && scope === preview?.scope && draft === preview.draft ? preview.cursor : undefined;
  const text = cursor ? cursor.items[cursor.index] : draft.text;
  useLayoutEffect(() => { killed.current = ""; }, [scope]);
  useLayoutEffect(() => {
    if (preview && !cursor) setPreview(undefined);
    const pending = position.current;
    position.current = undefined;
    if (!pending || pending.box.value !== text) return;
    pending.box.setSelectionRange(pending.caret, pending.caret);
    pending.box.scrollTop = pending.scrollTop ?? pending.box.scrollHeight;
  });

  function onKeyDownCapture(event: KeyboardEvent<HTMLTextAreaElement>) {
    const box = event.currentTarget;
    if (locked || box.disabled || box.readOnly || event.defaultPrevented || event.shiftKey || event.altKey ||
        event.metaKey || event.nativeEvent.isComposing || event.nativeEvent.keyCode === 229) return;
    const caret = box.selectionStart;
    const action = historyKey(event.key, event.ctrlKey);
    if (caret !== box.selectionEnd && action !== "restore") return;
    if (action && messages) {
      if (!cursor && (action === "restore" || action === "newer")) return;
      // Consecutive arrows can skim even long, multiline entries. Moving
      // the caret first leaves vertical movement to the textarea again.
      if (!event.ctrlKey && action !== "restore" && !(cursor && caret === text.length) &&
          !atEdge(box, action === "older")) return;
      const next = recall(cursor, action, draft.text, caret, messages);
      if (!next && !cursor && action !== "search") return;
      event.preventDefault();
      if (!next && !cursor) return;
      onRecall?.();
      const scrollTop = preview?.scrollTop ?? box.scrollTop;
      position.current = next ? { box, caret: next.items[next.index].length } : { box, caret: cursor?.caret ?? caret, scrollTop };
      setPreview(next ? { scope, draft, cursor: next, scrollTop } : undefined);
      return;
    }
    if (!event.ctrlKey || event.key.length !== 1) return;
    const edit = lineEdit(event.key, /Mac|iPhone|iPad|iPod/.test(navigator.platform), text, caret, killed.current);
    if (!edit) return;
    event.preventDefault();
    if (edit.move !== undefined) box.setSelectionRange(edit.move, edit.move);
    else {
      if (edit.from !== edit.to) killed.current = text.slice(edit.from, edit.to);
      replace(box, edit.from, edit.to, edit.insert);
    }
  }

  return { text, browsing: !!cursor, keys: {
    onKeyDownCapture,
    onInput: () => { if (cursor) setPreview(undefined); },
    "aria-keyshortcuts": cursor ? "ArrowUp ArrowDown Control+P Control+N Control+R Escape Control+G" :
      messages && !locked ? "ArrowUp Control+P Control+R" : undefined,
  } };
}
