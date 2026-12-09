/**
 * Browser entry: sibling packages vendored from
 *   ../mgl-common-ui.js
 *   ../mgl-web-ime.js
 */
import { initVisualViewport, install as installMongolianScroll } from "/static/vendor/mgl-common-ui/index.js"
import { MglIME } from "/static/vendor/mgl-web-ime/mgl-web-ime.js"

initVisualViewport()
installMongolianScroll({ selector: ".mn-surface" })

const imeInstances = new WeakMap()

function attachIme(el) {
  if (!(el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement)) return
  if (el.classList.contains("mn-input-latin") || el.type === "password" || el.type === "email") return
  if (imeInstances.has(el)) return
  try {
    const ime = new MglIME(el, { theme: "auto" })
    imeInstances.set(el, ime)
  } catch (err) {
    console.error("[mgl-web-ime]", err)
  }
}

function scan(root = document) {
  root.querySelectorAll?.("[data-mgl-ime], .mn-input:not(.mn-input-latin)").forEach(attachIme)
}

scan()
const mo = new MutationObserver((mutations) => {
  for (const m of mutations) {
    m.addedNodes.forEach((n) => {
      if (n.nodeType === 1) scan(n)
    })
  }
})
mo.observe(document.documentElement, { childList: true, subtree: true })
