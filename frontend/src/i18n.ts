export type Lang = 'en' | 'zh';

export interface Messages {
  tagline: string;
  statusAwake: string;
  statusAsleep: string;
  statusWatching: string;
  startAria: string;
  stopAria: string;
  captionIdle: string;
  captionActive: string;
  captionInfinite: string;
  captionCodexBusy: string;
  captionCodexIdle: string;
  codexTitle: string;
  codexDesc: string;
  codexDescBusy: string;
  codexDescIdle: string;
  codexPresetHint: string;
  dialStart: string;
  dialRemaining: string;
  dialUntilStopped: string;
  dialWatching: string;
  duration: string;
  endsAt: string;
  untilYouStop: string;
  presets: [string, string, string, string, string];
  keepDisplayTitle: string;
  keepDisplayDesc: string;
  switchAria: string;
  footer: string;
  languageAria: string;
  updateCheck: string;
  updateChecking: string;
  updateUpToDate: string;
  updateDownloading: string;
  updateVerifying: string;
  updatePreparing: string;
  updateReady: string;
  updateRestart: string;
  updateFailed: string;
  updateRetry: string;
  updateUnsupported: string;
  platforms: { darwin: string; windows: string; linux: string; other: string };
}

const en: Messages = {
  tagline: 'keep your computer awake',
  statusAwake: 'Awake',
  statusAsleep: 'Asleep',
  statusWatching: 'Monitoring',
  startAria: 'Start keeping the computer awake',
  stopAria: 'Stop keeping the computer awake',
  captionIdle: 'Your computer is free to sleep',
  captionActive: 'Keeping your {platform} awake',
  captionInfinite: 'Keeping your {platform} awake until you stop',
  captionCodexBusy: 'Following a Codex turn on your {platform}',
  captionCodexIdle: 'Codex is idle — the sleep lock releases shortly',
  codexTitle: 'Follow Codex tasks',
  codexDesc: 'Stay awake while a Codex turn runs, then release automatically',
  codexDescBusy: 'Codex is working — the sleep lock is held',
  codexDescIdle: 'Waiting for the next Codex task',
  codexPresetHint: 'presets are off while following Codex',
  dialStart: 'start',
  dialRemaining: 'remaining',
  dialUntilStopped: 'until stopped',
  dialWatching: 'monitoring',
  duration: 'Duration',
  endsAt: 'ends {time}',
  untilYouStop: 'until you stop',
  presets: ['15m', '30m', '1h', '2h', '∞'],
  keepDisplayTitle: 'Keep display awake',
  keepDisplayDesc: 'Stop the screen from dimming or locking',
  switchAria: 'Keep display awake',
  footer: 'Closing the window keeps StayUp in the menu bar; quitting releases the sleep lock.',
  languageAria: '切换到中文',
  updateCheck: 'Check for updates',
  updateChecking: 'Checking for updates…',
  updateUpToDate: 'You are on the latest version',
  updateDownloading: 'Downloading update {percent}%',
  updateVerifying: 'Verifying update…',
  updatePreparing: 'Preparing update…',
  updateReady: 'Version {version} is ready',
  updateRestart: 'Restart to update',
  updateFailed: 'Update failed',
  updateRetry: 'Retry',
  updateUnsupported: 'Automatic updates are unavailable on this platform',
  platforms: { darwin: 'Mac', windows: 'PC', linux: 'computer', other: 'computer' },
};

const zh: Messages = {
  tagline: '让电脑保持清醒',
  statusAwake: '已唤醒',
  statusAsleep: '休眠中',
  statusWatching: '监测中',
  startAria: '开始防止电脑休眠',
  stopAria: '停止防止电脑休眠',
  captionIdle: '电脑可以正常休眠',
  captionActive: '正在保持电脑清醒',
  captionInfinite: '正在保持电脑清醒，直到你停止',
  captionCodexBusy: '正在跟随 Codex 任务，保持电脑清醒',
  captionCodexIdle: 'Codex 已空闲，稍后自动解除休眠锁',
  codexTitle: '跟随 Codex 任务',
  codexDesc: 'Codex 执行任务时保持清醒，任务结束后自动释放',
  codexDescBusy: 'Codex 正在执行任务，已阻止休眠',
  codexDescIdle: '等待下一次 Codex 任务',
  codexPresetHint: '跟随时段不可用',
  dialStart: '开始',
  dialRemaining: '剩余',
  dialUntilStopped: '直到停止',
  dialWatching: '监测中',
  duration: '时长',
  endsAt: '{time} 结束',
  untilYouStop: '直到手动停止',
  presets: ['15分', '30分', '1小时', '2小时', '∞'],
  keepDisplayTitle: '保持屏幕常亮',
  keepDisplayDesc: '阻止屏幕变暗或自动锁定',
  switchAria: '保持屏幕常亮',
  footer: '关闭窗口后仍在菜单栏运行；退出时自动解除防休眠。',
  languageAria: 'Switch to English',
  updateCheck: '检查更新',
  updateChecking: '正在检查更新…',
  updateUpToDate: '已是最新版本',
  updateDownloading: '正在下载更新 {percent}%',
  updateVerifying: '正在校验更新…',
  updatePreparing: '正在准备更新…',
  updateReady: '新版本 {version} 已就绪',
  updateRestart: '重启以更新',
  updateFailed: '更新失败',
  updateRetry: '重试',
  updateUnsupported: '此平台暂不支持自动更新',
  platforms: { darwin: '你的 Mac', windows: '你的电脑', linux: '你的电脑', other: '你的电脑' },
};

export const messages: Record<Lang, Messages> = { en, zh };

const STORAGE_KEY = 'stayup:lang';

export function detectLang(): Lang {
  try {
    const saved = localStorage.getItem(STORAGE_KEY);
    if (saved === 'zh' || saved === 'en') return saved;
  } catch {
    // localStorage can be unavailable; fall back to the system language.
  }
  return navigator.language.toLowerCase().startsWith('zh') ? 'zh' : 'en';
}

export function rememberLang(lang: Lang): void {
  try {
    localStorage.setItem(STORAGE_KEY, lang);
  } catch {
    // Ignore persistence failures.
  }
}
