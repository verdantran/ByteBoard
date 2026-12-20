<script>
  // What every page shares: the field behind it, the header, the toasts and
  // the light a matrix throws on the page around it.
  import { onMount } from 'svelte';
  import { route } from './lib/router.svelte.js';
  import Field from './components/Field.svelte';
  import Header from './components/Header.svelte';
  import Toasts from './components/Toasts.svelte';
  import Ask from './components/Ask.svelte';
  import Overview from './pages/Overview.svelte';
  import Library from './pages/Library.svelte';
  import AppPage from './pages/AppPage.svelte';
  import Add from './pages/Add.svelte';
  import Settings from './pages/Settings.svelte';
  import React from './pages/React.svelte';
  import Login from './pages/Login.svelte';
  import NotFound from './pages/NotFound.svelte';

  const pages = { '/': Overview, '/library': Library, '/app': AppPage, '/add': Add, '/settings': Settings, '/react': React, '/login': Login };
  const Page = $derived(pages[route.path] ?? NotFound);

  // A glow marked data-ambient takes the colour of the matrix beside it, the
  // way a lit panel colours the wall behind it. led.js works the colour out
  // as it draws and leaves it on the matrix element.
  onMount(() => {
    const timer = setInterval(() => {
      for (const glow of document.querySelectorAll('.glow[data-ambient]')) {
        const light = glow.parentElement.querySelector('.matrix')?.dataset.light || '';
        if (glow.dataset.ambient !== light) glow.style.background = glow.dataset.ambient = light; // '' falls back to the stylesheet's colour
      }
    }, 500);
    return () => clearInterval(timer);
  });
</script>

<Field />
<Header />
{#key route.path + (route.path === '/app' ? route.query : '')}
  <Page />
{/key}
<Toasts />
<Ask />
