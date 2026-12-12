<script lang="ts">
  import { onMount } from 'svelte';
  import { Events } from '@wailsio/runtime';
  import { KeepAwakeService, MenuService } from '../bindings/github.com/yearnfar/stayup';
  import type { Status } from '../bindings/github.com/yearnfar/stayup';
  import { StayupStatus } from '../bindings/events';
  import { detectLang, messages, rememberLang, type Lang } from './i18n';

  const PRESETS = [15, 30, 60, 120, 0];

  const RING_RADIUS = 92;
  const RING_CIRCUMFERENCE = 2 * Math.PI * RING_RADIUS;

  const emptyStatus: Status = {
    active: false,
    infinite: false,
    endsAt: '',
    durationSeconds: 0,
    remainingSeconds: 0,
    keepDisplayAwake: true,
    platform: '',
    error: '',
  };

  let status = $state<Status>(emptyStatus);
  let selectedMinutes = $state(30);
  let busy = $state(false);
  let now = $state(Date.now());
  let lang = $state<Lang>(detectLang());

  const t = $derived(messages[lang]);
  // The backend owns this preference: the native menu can change it while the
  // window is hidden, so never keep a separate local copy here.
  const keepDisplay = $derived(status.keepDisplayAwake);

  const remaining = $derived(
    status.active && status.endsAt
      ? Math.max(0, Math.ceil((Date.parse(status.endsAt) - now) / 1000))
      : 0,
  );

  const progress = $derived.by(() => {
    if (!status.active) return 0;
    if (status.infinite) return 0.72;
    if (!status.durationSeconds) return 0;
    return Math.min(1, Math.max(0, remaining / status.durationSeconds));
  });

  const dashOffset = $derived(RING_CIRCUMFERENCE * (1 - progress));

  const platformName = $derived(
    t.platforms[status.platform as keyof typeof t.platforms] ?? t.platforms.other,
  );

  const caption = $derived.by(() => {
    if (status.error) return status.error;
    if (!status.active) return t.captionIdle;
    const template = status.infinite ? t.captionInfinite : t.captionActive;
    return template.replace('{platform}', platformName);
  });

  function formatClock(seconds: number): string {
    if (status.infinite) return '∞';
    const h = Math.floor(seconds / 3600);
    const m = Math.floor((seconds % 3600) / 60);
    const s = seconds % 60;
    if (h > 0) return `${h}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
    return `${m}:${String(s).padStart(2, '0')}`;
  }

  function formatEndsAt(iso: string): string {
    const locale = lang === 'zh' ? 'zh-CN' : 'en-US';
    return new Date(iso).toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' });
  }

  function toggleLanguage(): void {
    lang = lang === 'zh' ? 'en' : 'zh';
    rememberLang(lang);
  }

  async function refresh(): Promise<void> {
    try {
      status = await KeepAwakeService.GetStatus();
      now = Date.now();
    } catch (err) {
      console.error(err);
    }
  }

  async function toggle(): Promise<void> {
    if (busy) return;
    busy = true;
    try {
      status = status.active
        ? await KeepAwakeService.Stop()
        : await KeepAwakeService.Start(selectedMinutes, keepDisplay);
      now = Date.now();
    } catch (err) {
      console.error(err);
      await refresh();
    } finally {
      busy = false;
    }
  }

  async function toggleDisplay(): Promise<void> {
    busy = true;
    try {
      status = await KeepAwakeService.SetKeepDisplayAwake(!keepDisplay);
    } catch (err) {
      console.error(err);
      await refresh();
    } finally {
      busy = false;
    }
  }

  onMount(() => {
    refresh();

    const off = Events.On(StayupStatus, (event: { data: Status }) => {
      status = event.data;
      now = Date.now();
    });
    // Refresh when the window is shown again so the UI catches up with menu
    // changes even if an event was missed while hidden.
    const offShow = Events.On('common:WindowShow', () => refresh());
    const ticker = window.setInterval(() => {
      now = Date.now();
      if (status.active && !status.infinite && remaining <= 0) refresh();
    }, 500);

    return () => {
      off();
      offShow();
      window.clearInterval(ticker);
    };
  });

  $effect(() => {
    document.documentElement.lang = lang === 'zh' ? 'zh-CN' : 'en';
    // Keep the native menu bar in the same language as the window.
    void MenuService.SetLanguage(lang).catch((err) => console.error(err));
  });
</script>

<div class="shell">
  <header class="topbar">
    <div class="brand">
      <div class="brand-mark" aria-hidden="true">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
          <path d="M20.2 14.6A8.4 8.4 0 1 1 9.4 3.8a6.9 6.9 0 0 0 10.8 10.8Z" />
          <path d="M17 4.5v2.2M15.9 5.6h2.2" />
        </svg>
      </div>
      <div class="brand-text">
        <h1>StayUp</h1>
        <span>{t.tagline}</span>
      </div>
    </div>

    <div class="topbar-right">
      <button
        class="lang-switch"
        onclick={toggleLanguage}
        aria-label={t.languageAria}
        title={t.languageAria}
      >
        {lang === 'zh' ? 'EN' : '中文'}
      </button>
      <div class="status-pill" class:is-on={status.active}>
        <span class="status-dot"></span>
        {status.active ? t.statusAwake : t.statusAsleep}
      </div>
    </div>
  </header>

  <section class="hero">
    <div class="dial-wrap">
      <svg class="ring" class:is-on={status.active} viewBox="0 0 200 200" aria-hidden="true">
        <defs>
          <linearGradient id="ring-grad" x1="0" y1="0" x2="1" y2="1">
            <stop offset="0%" stop-color="#5eead4" />
            <stop offset="100%" stop-color="#38bdf8" />
          </linearGradient>
        </defs>
        <circle class="ring-track" cx="100" cy="100" r={RING_RADIUS} />
        {#if status.active}
          <circle
            class="ring-progress"
            class:indeterminate={status.infinite}
            cx="100"
            cy="100"
            r={RING_RADIUS}
            stroke-dasharray={status.infinite
              ? `${RING_CIRCUMFERENCE * 0.28} ${RING_CIRCUMFERENCE * 0.72}`
              : RING_CIRCUMFERENCE}
            stroke-dashoffset={status.infinite ? 0 : dashOffset}
          />
        {/if}
      </svg>

      <button
        class="dial"
        class:is-on={status.active}
        class:pending={busy}
        onclick={toggle}
        aria-label={status.active ? t.stopAria : t.startAria}
      >
        {#if status.active}
          <span class="dial-time">{formatClock(remaining)}</span>
          <span class="dial-sub">{status.infinite ? t.dialUntilStopped : t.dialRemaining}</span>
        {:else}
          <svg class="power-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round">
            <path d="M12 3v8" />
            <path d="M17.5 6.6a7.5 7.5 0 1 1-11 0" />
          </svg>
          <span class="dial-sub">{t.dialStart}</span>
        {/if}
      </button>
    </div>

    <p class="caption" class:is-error={!!status.error}>{caption}</p>
  </section>

  <section class="presets" aria-label={t.duration}>
    <div class="section-label">
      <span>{t.duration}</span>
      {#if status.active && !status.infinite}
        <span class="section-hint">{t.endsAt.replace('{time}', formatEndsAt(status.endsAt))}</span>
      {:else}
        <span class="section-hint">{t.untilYouStop}</span>
      {/if}
    </div>
    <div class="preset-row">
      {#each PRESETS as minutes, i (minutes)}
        <button
          class="preset"
          class:selected={selectedMinutes === minutes}
          disabled={status.active}
          onclick={() => (selectedMinutes = minutes)}
        >
          {t.presets[i]}
        </button>
      {/each}
    </div>
  </section>

  <section class="options">
    <div class="option">
      <div class="option-text">
        <span class="option-title">{t.keepDisplayTitle}</span>
        <span class="option-desc">{t.keepDisplayDesc}</span>
      </div>
      <button
        class="switch"
        class:is-on={keepDisplay}
        role="switch"
        aria-checked={keepDisplay}
        aria-label={t.switchAria}
        onclick={toggleDisplay}
      >
        <span class="knob"></span>
      </button>
    </div>
  </section>

  <footer class="footer">
    <span>{t.footer}</span>
    <span class="version">v0.1.0</span>
  </footer>
</div>
