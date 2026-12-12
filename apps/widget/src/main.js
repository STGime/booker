import { mount, unmount } from 'svelte';
import Widget from './Widget.svelte';
import Launcher from './Launcher.svelte';
import brand from '../../../packages/brand/brand.json';

const ATTRS = ['api', 'venue', 'lang', 'offer', 'offers', 'theme', 'booking', 'token', 'mode', 'label'];

// <booking-widget api="https://api…" venue="schwarzlicht-insel" lang="de" theme="dark">
// offers="bowling,kids-party" shows only those offers. theme (light|dark)
// overrides the venue's theme mode; CSS variables on the element override
// the venue's colours (see README).
// With booking="…" token="…" (or #booking=…&token=…&venue=… in the page URL) it
// opens the guest's manage view for that booking instead.
// mode="button" shows a "Book now" button in its place, mode="floating" one
// fixed at the bottom right; either opens the widget in a popup. label="…"
// words the button (default: the venue's own heading, else "Book now").
// The tag name comes from brand.json (widgetTag) so it changes with the product name.
export class BookingWidgetElement extends HTMLElement {
  static observedAttributes = ATTRS;
  #app = null;

  connectedCallback() {
    this.#render();
  }

  disconnectedCallback() {
    if (this.#app) unmount(this.#app);
    this.#app = null;
  }

  attributeChangedCallback() {
    if (this.isConnected) this.#render();
  }

  #render() {
    if (this.#app) unmount(this.#app);
    const props = Object.fromEntries(ATTRS.map((a) => [a, this.getAttribute(a) || '']));
    const { mode, label, ...widget } = props;
    // the manage link (booking + token) always opens the full widget
    const button = ['button', 'floating'].includes(mode) && !(widget.booking && widget.token);
    this.#app = button ? mount(Launcher, { target: this, props: { ...widget, mode, label } }) : mount(Widget, { target: this, props: widget });
  }
}

export const tagName = brand.widgetTag;

if (typeof customElements !== 'undefined' && !customElements.get(tagName)) {
  customElements.define(tagName, BookingWidgetElement);
}
