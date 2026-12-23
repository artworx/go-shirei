//go:build linux && !android && (amd64 || arm64)

package webview

import (
	"encoding/json"

	"go.hasen.dev/shirei"
)

// On Wayland only a window with the keyboard focus may use the clipboard, and
// GTK's windows here never have it. So a script in the page reports what is
// copied and takes what is pasted, and the app's own window does the rest. On
// X11 GTK does it all.

const clipboardName = "shireiClipboard"

const clipboardScript = `(() => {
  const handler = webkit.messageHandlers.` + clipboardName + `;
  const copied = (text) => { if (text) handler.postMessage(String(text)); };
  const selected = () => {
    const e = document.activeElement;
    if (e && (e.tagName === "TEXTAREA" || e.tagName === "INPUT") && e.selectionStart != null)
      return e.type === "password" ? "" : e.value.slice(e.selectionStart, e.selectionEnd);
    return String(getSelection());
  };
  for (const kind of ["copy", "cut"])
    addEventListener(kind, (e) => copied(e.defaultPrevented ? e.clipboardData.getData("text/plain") : selected()));
  if (window.Clipboard) {
    const { writeText, write } = Clipboard.prototype;
    Clipboard.prototype.writeText = async function (text) {
      await writeText.call(this, text);
      copied(text);
    };
    Clipboard.prototype.write = async function (items) {
      await write.call(this, items);
      for (const item of items) if (item.types.includes("text/plain")) copied(await (await item.getType("text/plain")).text());
    };
  }
  const paste = (text) => {
    const e = document.activeElement || document.body;
    if (e.tagName === "IFRAME") {
      e.contentWindow.postMessage({ shireiPaste: text }, "*");
      return;
    }
    const clipboardData = new DataTransfer();
    clipboardData.setData("text/plain", text);
    if (e.dispatchEvent(new ClipboardEvent("paste", { clipboardData, bubbles: true, cancelable: true, composed: true })))
      document.execCommand("insertText", false, text);
  };
  addEventListener("message", (e) => {
    if (e.source !== parent || typeof e.data?.shireiPaste !== "string") return;
    e.stopImmediatePropagation();
    paste(e.data.shireiPaste);
  }, true);
  if (parent === window) addEventListener("shirei-paste", (e) => paste(e.detail));
})();`

func (n *native) paste(text string) {
	quoted, _ := json.Marshal(text)
	n.eval(`dispatchEvent(new CustomEvent("shirei-paste", { detail: ` + string(quoted) + ` }))`)
}

// copy takes what the page copied. As in a browser, it needs the user.
func (n *native) copy(text string) {
	if n.gesturesReal() {
		shirei.RequestTextCopy(text)
	}
}
