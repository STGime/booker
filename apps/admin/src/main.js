import { mount } from 'svelte';
import '@fontsource/ibm-plex-sans/latin-400.css';
import '@fontsource/ibm-plex-sans/latin-500.css';
import '@fontsource/ibm-plex-sans/latin-600.css';
import '@fontsource/ibm-plex-mono/latin-400.css';
import './theme.css';
import App from './App.svelte';
import brand from '../../../packages/brand/brand.json';
import { applyBrand } from './lib/favicon.js';
import { startPwa, takeOpenLink } from './lib/pwa.js';

applyBrand(document, brand);
takeOpenLink(); // before the app reads its venue
startPwa();

mount(App, { target: document.getElementById('app') });
