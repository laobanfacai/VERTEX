"use client";

import { useEffect, useRef } from "react";

/** A single decorative layer shared by pointer and keyboard focus.
 * The underlying menu owns all events and selection state. */
export function MenuLight() {
  const light = useRef<HTMLSpanElement>(null);

  useEffect(() => {
    const layer = light.current;
    const list = layer?.parentElement;
    if (!layer || !list) return;

    const query = '[data-sidebar="menu-button"],[data-sidebar="menu-sub-button"]';
    let active: HTMLElement | null = null;
    let frame = 0;
    let x: number | null = null;

    const render = () => {
      frame = 0;
      if (!active || !list.contains(active) || active.dataset.active === "true") {
        layer.removeAttribute("data-lit");
        return;
      }
      const box = active.getBoundingClientRect();
      const parent = list.getBoundingClientRect();
      const left = box.left - parent.left;
      const y = box.top - parent.top + list.scrollTop;
      layer.style.width = `${box.width}px`;
      layer.style.height = `${box.height}px`;
      layer.style.transform = `translate3d(${left}px, ${y}px, 0)`;
      layer.style.setProperty("--shine", x === null ? "18%" : `${x - box.left}px`);
      if (!layer.hasAttribute("data-lit")) {
        // Settle on the first item before enabling travel between rows.
        layer.getBoundingClientRect();
        layer.setAttribute("data-lit", "");
      }
    };
    const queue = (item: EventTarget | null, pointer: number | null = null) => {
      active = item instanceof Element ? item.closest<HTMLElement>(query) : null;
      x = pointer;
      if (!frame) frame = requestAnimationFrame(render);
    };
    const move = (event: PointerEvent) => {
      if (event.pointerType !== "touch") queue(event.target, event.clientX);
    };
    const focus = (event: FocusEvent) => queue(event.target);
    const clear = () => queue(null);
    const leave = () => queue(list.querySelector(":focus-visible"));
    // Keep the selected subpage below the sticky label without moving the document.
    let selected: HTMLElement | null = null;
    let revealFrame = 0;
    const sidebar = list.closest<HTMLElement>("[data-collapsible]");
    let isRail = false;
    const reveal = () => {
      const collapsed = sidebar?.dataset.collapsible === "icon";
      if (collapsed && !isRail) list.scrollTop = 0;
      isRail = collapsed;
      const next = list.querySelector<HTMLElement>(
        collapsed
          ? '[data-sidebar="menu-button"][data-active="true"]'
          : '[data-sidebar="menu-sub-button"][data-active="true"]',
      );
      if (next === selected) return;
      selected = next;
      cancelAnimationFrame(revealFrame);
      if (!next) return;
      revealFrame = requestAnimationFrame(() => {
        const item = next.getBoundingClientRect();
        const viewport = list.getBoundingClientRect();
        if (!item.height || !viewport.height) return;
        const padding = Number.parseFloat(getComputedStyle(list).scrollPaddingTop) || 0;
        if (item.top < viewport.top + padding || item.bottom > viewport.bottom - 8) {
          list.scrollTop += item.top - viewport.top - (viewport.height + padding - item.height) / 2;
        }
      });
    };
    const selection = new MutationObserver(reveal);
    if (sidebar) selection.observe(sidebar, { attributeFilter: ["data-collapsible"] });
    selection.observe(list, { subtree: true, childList: true, attributeFilter: ["data-active"] });
    reveal();
    const observer = new ResizeObserver(clear);
    observer.observe(list);
    list.addEventListener("pointermove", move, { passive: true });
    list.addEventListener("pointerleave", leave);
    list.addEventListener("focusin", focus);
    list.addEventListener("focusout", clear);
    list.addEventListener("scroll", clear, { passive: true });
    return () => {
      selection.disconnect();
      cancelAnimationFrame(revealFrame);
      observer.disconnect();
      if (frame) cancelAnimationFrame(frame);
      list.removeEventListener("pointermove", move);
      list.removeEventListener("pointerleave", leave);
      list.removeEventListener("focusin", focus);
      list.removeEventListener("focusout", clear);
      list.removeEventListener("scroll", clear);
    };
  }, []);
  return <span ref={light} aria-hidden="true" className="vx-menu-light" />;
}
