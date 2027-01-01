// Media queries inside srcdoc use the available reading pane width.
const narrowMailStyle = `
  @media (max-width: 640px) {
    html, body, table, td, th, div, center, pre, img {
      min-width: 0 !important;
      overflow-wrap: anywhere;
    }
    html, body, table, div, center, pre, img {
      max-width: 100% !important;
    }
    /* Fixed-width descendants otherwise set a table's intrinsic minimum width. */
    table[width], table[style*="width" i] { table-layout: fixed !important; }
    td[nowrap], th[nowrap] { white-space: normal !important; }
    pre { white-space: pre-wrap !important; }
  }
`

// Leave responsive newsletters and their column proportions alone. Apply the
// fallback only to a document that actually overflows its narrow reading pane.
export function fitNarrowMail(doc: Document) {
  const root = doc.documentElement
  if (!root.clientWidth || root.clientWidth > 640 || root.scrollWidth <= root.clientWidth) return
  if (doc.head.querySelector("style[data-mail-fit]")) return
  const style = doc.createElement("style")
  style.setAttribute("data-mail-fit", "")
  style.textContent = narrowMailStyle
  doc.head.append(style)
}
