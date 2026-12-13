import { mount } from 'svelte';
// Geist and Geist Mono, served from here rather than a font service.
import '@fontsource-variable/geist/wght.css';
import '@fontsource-variable/geist-mono/wght.css';
import './style.css';
import App from './App.svelte';

mount(App, { target: document.getElementById('app') });

// Keep the dashboard's files for opening it offline (see sw.js). Browsers
// only allow this over trusted HTTPS or on localhost.
if (import.meta.env.PROD && 'serviceWorker' in navigator) {
  addEventListener('load', () => { navigator.serviceWorker.register('/sw.js').catch(() => {}); });
}
