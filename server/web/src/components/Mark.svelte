<script>
  // The name set in the matrix's own 5x7 font on a strip of LEDs. They light
  // from left to right the first time the strip scrolls into view.
  import { onMount } from 'svelte';
  import { textDots } from '../lib/led.js';

  let el, canvas;

  onMount(() => {
    const reduce = matchMedia('(prefers-reduced-motion: reduce)');
    const { dots, width } = textDots('BYTEBOARD');
    const PAD = 2, COLS = width + PAD * 2, ROWS = 7 + PAD * 2;
    const ctx = canvas.getContext('2d');
    let lit = reduce.matches ? 1 : 0;
    let raf = 0;

    const draw = () => {
      const dpr = Math.min(devicePixelRatio || 1, 2);
      const cssW = el.clientWidth - parseFloat(getComputedStyle(el).paddingLeft) * 2;
      if (cssW <= 0) return;
      const pitch = cssW * dpr / COLS;
      canvas.width = Math.round(cssW * dpr); canvas.height = Math.round(pitch * ROWS);
      canvas.style.height = canvas.height / dpr + 'px';
      const dot = (c, r) => { ctx.beginPath(); ctx.arc((c + 0.5) * pitch, (r + 0.5) * pitch, pitch * 0.36, 0, 6.283); ctx.fill(); };
      ctx.fillStyle = 'rgba(255, 255, 255, 0.07)';
      for (let r = 0; r < ROWS; r++) for (let c = 0; c < COLS; c++) dot(c, r);
      // The leading few columns glow amber, like a line being drawn.
      const edge = lit * (COLS + 4);
      for (const [x, y] of dots) {
        const c = x + PAD;
        if (c >= edge) continue;
        ctx.fillStyle = lit < 1 && c >= edge - 4 ? '#ffb866' : '#f5f5f7';
        dot(c, y + PAD);
      }
    };

    const ro = new ResizeObserver(draw);
    ro.observe(el);
    const io = new IntersectionObserver((entries) => {
      if (lit === 1 || !entries.some((e) => e.isIntersecting)) return;
      io.disconnect();
      const t0 = performance.now();
      const step = (now) => {
        lit = Math.min(1, (now - t0) / 1500);
        draw();
        if (lit < 1) raf = requestAnimationFrame(step);
      };
      raf = requestAnimationFrame(step);
    }, { threshold: 0.5 });
    io.observe(el);

    return () => { ro.disconnect(); io.disconnect(); cancelAnimationFrame(raf); };
  });
</script>

<div class="mark" aria-hidden="true" bind:this={el}><canvas bind:this={canvas}></canvas></div>
