<script>
  // The header: the name, and the links in a glass capsule. A bubble rests on
  // the current page's link and flows to whichever link the pointer is over.
  import { onMount, tick } from 'svelte';
  import { route } from '../lib/router.svelte.js';
  import { session, signOut, loginURL } from '../lib/session.svelte.js';

  let bar, bubble;
  let live = $state(false);
  const on = (path) => (route.path === path ? 'page' : undefined);

  const home = () => bar.querySelector('a[aria-current="page"]:not(.pill)');
  function place(el) {
    if (!el || !el.offsetWidth) { bubble.style.opacity = '0'; return; }
    bubble.style.opacity = '1';
    bubble.style.left = el.offsetLeft + 'px'; bubble.style.top = el.offsetTop + 'px';
    bubble.style.width = el.offsetWidth + 'px'; bubble.style.height = el.offsetHeight + 'px';
  }
  // The pointer may still be over the bar from the click that changed the page.
  const settle = () => place(bar.querySelector('a:not(.pill):hover, button:hover') || home());
  const enter = (e) => { if (e.pointerType !== 'touch') place(e.currentTarget); };
  const focus = (e) => place(e.currentTarget);
  const blur = () => place(home());

  onMount(() => {
    place(home());
    requestAnimationFrame(() => requestAnimationFrame(() => { live = true; })); // no slide-in from nowhere
    const ro = new ResizeObserver(settle); // links come and go, and sizes change with the window
    ro.observe(bar);
    return () => ro.disconnect();
  });

  // Move to the new page's link once it is marked.
  $effect(() => {
    void route.path; void session.auth; void session.canInstall;
    tick().then(() => { if (bar) place(home()); });
  });
</script>

<header class="top">
  <a class="wordmark" href="/" aria-label="ByteBoard home">ByteBoard</a>
  <nav aria-label="Primary" bind:this={bar} onpointerleave={() => place(home())}>
    <span class="nav-bubble" class:live aria-hidden="true" bind:this={bubble}></span>
    <a href="/" aria-current={on('/')} onpointerenter={enter} onfocus={focus} onblur={blur}>Overview</a>
    <a href="/library" aria-current={on('/library')} onpointerenter={enter} onfocus={focus} onblur={blur}>Library</a>
    <a href="/add" data-nav="install" aria-current={on('/add')} onpointerenter={enter} onfocus={focus} onblur={blur}>Add apps</a>
    <a href="/react" data-nav="admin" aria-current={on('/react')} onpointerenter={enter} onfocus={focus} onblur={blur}>React</a>
    <a href="/settings" data-nav="admin" aria-current={on('/settings')} onpointerenter={enter} onfocus={focus} onblur={blur}>Settings</a>
    <button type="button" data-nav="admin" onclick={signOut} onpointerenter={enter} onfocus={focus} onblur={blur}>Sign out</button>
    <a href={route.path === '/login' ? '/login' + route.query : loginURL()} class="pill" data-nav="guest" aria-current={on('/login')}>Sign in</a>
  </nav>
</header>
