<script>
  // The header: the name, and the links in a glass capsule. A bubble rests on
  // the current page's link and flows to whichever link the pointer is over.
  import { onMount, tick } from 'svelte';
  import { route } from '../lib/router.svelte.js';
  import { session, signOut, loginURL } from '../lib/session.svelte.js';
  import { boards, loadBoards, chooseBoard, severalBoards, chosenBoard } from '../lib/boards.svelte.js';

  let bar, bubble;
  let picking = $state(false); // the list of boards is open
  let pick = $state();
  const current = $derived(chosenBoard());

  // The boards are only listed for someone signed in.
  $effect(() => {
    if (session.auth !== 'admin') { boards.list = []; return; }
    loadBoards();
    const timer = setInterval(() => { if (!document.hidden) loadBoards(); }, 15000);
    return () => clearInterval(timer);
  });

  function choose(id) {
    chooseBoard(id);
    picking = false;
    pick?.querySelector('button')?.focus();
  }
  const outside = (e) => { if (picking && !pick?.contains(e.target)) picking = false; };
  const escape = (e) => { if (picking && e.key === 'Escape') { picking = false; pick?.querySelector('button')?.focus(); } };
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

<svelte:window onpointerdown={outside} onkeydown={escape} />

<header class="top">
  <a class="wordmark" href="/" aria-label="ByteBoard home">ByteBoard</a>
  {#if severalBoards()}
    <div class="board-pick" bind:this={pick}>
      <button type="button" class="board-pill" aria-haspopup="true" aria-expanded={picking}
        title="Choose which board skip, show, messages and reactions go to" onclick={() => { picking = !picking; }}>
        <span class="dot-live" class:off={current && !current.online} class:all={!current} aria-hidden="true"></span>
        <span class="board-name">{current ? current.name : 'All boards'}</span>
        <svg width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 4.5 6 7.5 9 4.5"/></svg>
      </button>
      {#if picking}
        <div class="board-menu" role="group" aria-label="Boards">
          <button type="button" aria-pressed={!current} onclick={() => choose('')}>
            <span class="dot-live all" aria-hidden="true"></span>
            <span class="board-row"><strong>All boards</strong><span>{boards.list.length} paired · {boards.list.filter((d) => d.online).length} online</span></span>
          </button>
          {#each boards.list as d (d.id)}
            <button type="button" aria-pressed={current?.id === d.id} onclick={() => choose(d.id)}>
              <span class="dot-live" class:off={!d.online} aria-hidden="true"></span>
              <span class="board-row"><strong>{d.name}</strong><span>{d.online ? (d.showing ? 'Online · showing ' + d.showing.name : 'Online') : 'Offline'}</span></span>
            </button>
          {/each}
          <span class="board-note">Skip, Show on matrix, messages and reactions go to the board you pick. Pause, playlists and brightness are shared by all boards.</span>
        </div>
      {/if}
    </div>
  {/if}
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
