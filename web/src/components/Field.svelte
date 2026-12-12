<script>
  // The drifting field of points behind every page. Each point's place is
  // worked out from the clock alone, so it carries on wherever it left off.
  import { onMount } from 'svelte';

  let canvas;

  onMount(() => {
    const reduce = matchMedia('(prefers-reduced-motion: reduce)');
    const ctx = canvas.getContext('2d');

    let seed = 7;
    const rand = () => {
      seed = (seed + 0x6D2B79F5) | 0;
      let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
      t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
      return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
    const points = Array.from({ length: 170 }, () => {
      const a = rand() * Math.PI * 2, speed = 0.0015 + rand() * 0.006;
      return {
        x: rand(), y: rand(), vx: Math.cos(a) * speed, vy: Math.sin(a) * speed,
        r: 0.7 + rand() * 1.2, lum: 0.07 + rand() * 0.15, warm: rand() < 0.1, beat: 0.2 + rand() * 0.5, phase: rand() * 6.283,
      };
    });

    let w = 1, h = 1, dpr = 1, count = points.length;
    // The pointer parts the field a little and brightens what is near it.
    const ptr = { x: -999, y: -999, tx: -999, ty: -999 };
    const fract = (v) => v - Math.floor(v);

    function draw() {
      const t = (Date.now() - 1.7e12) / 1000;
      ptr.x += (ptr.tx - ptr.x) * 0.12; ptr.y += (ptr.ty - ptr.y) * 0.12;
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, w, h);
      const reach = 170;
      for (let i = 0; i < count; i++) {
        const p = points[i];
        let x = fract(p.x + p.vx * t) * (w + 40) - 20;
        let y = fract(p.y + p.vy * t) * (h + 40) - 20;
        let a = p.lum * (0.7 + 0.3 * Math.sin(t * p.beat + p.phase));
        const dx = x - ptr.x, dy = y - ptr.y, d = Math.hypot(dx, dy);
        if (d < reach) {
          const k = (1 - d / reach) ** 2;
          x += dx / (d + 1) * k * 22; y += dy / (d + 1) * k * 22;
          a += k * 0.35;
        }
        ctx.fillStyle = p.warm ? `rgba(255,184,102,${a})` : `rgba(186,196,255,${a})`;
        ctx.beginPath();
        ctx.arc(x, y, p.r, 0, 6.283);
        ctx.fill();
      }
    }

    const resize = () => {
      w = innerWidth; h = innerHeight;
      dpr = Math.min(devicePixelRatio || 1, 1.5);
      canvas.width = Math.round(w * dpr); canvas.height = Math.round(h * dpr);
      count = w <= 820 ? 70 : points.length;
      draw();
    };
    const move = (e) => {
      if (e.pointerType === 'touch') return;
      if (ptr.x < -900) { ptr.x = e.clientX; ptr.y = e.clientY; }
      ptr.tx = e.clientX; ptr.ty = e.clientY;
    };
    const leave = () => { ptr.tx = ptr.ty = ptr.x = ptr.y = -999; };

    addEventListener('resize', resize);
    addEventListener('pointermove', move);
    document.addEventListener('pointerleave', leave);
    resize();

    let raf = 0, last = 0;
    const frame = (now) => {
      raf = requestAnimationFrame(frame);
      if (document.hidden || now - last < 30) return;
      last = now;
      draw();
    };
    if (!reduce.matches) raf = requestAnimationFrame(frame);

    return () => {
      cancelAnimationFrame(raf);
      removeEventListener('resize', resize);
      removeEventListener('pointermove', move);
      document.removeEventListener('pointerleave', leave);
    };
  });
</script>

<canvas id="stage" aria-hidden="true" bind:this={canvas}></canvas>
