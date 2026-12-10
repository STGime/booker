import { mount } from 'svelte';
import '@fontsource/ibm-plex-sans/latin-400.css';
import '@fontsource/ibm-plex-sans/latin-500.css';
import '@fontsource/ibm-plex-sans/latin-600.css';
import '@fontsource/ibm-plex-mono/latin-400.css';
import './theme.css';
import App from './App.svelte';
import brand from '../../../packages/brand/brand.json';
import { applyBrand } from './lib/favicon.js';

applyBrand(document, brand);

mount(App, { target: document.getElementById('app') });
