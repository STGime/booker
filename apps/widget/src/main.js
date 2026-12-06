import { mount, unmount } from 'svelte';
import Widget from './Widget.svelte';
import brand from '../../../packages/brand/brand.json';

const ATTRS = ['api', 'venue', 'lang', 'offer', 'theme', 'booking', 'token'];

// <booking-widget api="https://api…" venue="schwarzlicht-insel" lang="de" theme="dark">
// With booking="…" token="…" (or #booking=…&token=…&venue=… in the page URL) it
// opens the guest's manage view for that booking instead.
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
    props.theme ||= 'light';
    this.#app = mount(Widget, { target: this, props });
  }
}

export const tagName = brand.widgetTag;

if (typeof customElements !== 'undefined' && !customElements.get(tagName)) {
  customElements.define(tagName, BookingWidgetElement);
}
