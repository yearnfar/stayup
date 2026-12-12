export type Lang = 'en' | 'zh';

export interface Messages {
  tagline: string;
  statusAwake: string;
  statusAsleep: string;
  startAria: string;
  stopAria: string;
  captionIdle: string;
  captionActive: string;
  captionInfinite: string;
  dialStart: string;
  dialRemaining: string;
  dialUntilStopped: string;
  duration: string;
  endsAt: string;
  untilYouStop: string;
  presets: [string, string, string, string, string];
  keepDisplayTitle: string;
  keepDisplayDesc: string;
  switchAria: string;
  footer: string;
  languageAria: string;
  platforms: { darwin: string; windows: string; linux: string; other: string };
}

const en: Messages = {
  tagline: 'keep your computer awake',
  statusAwake: 'Awake',
  statusAsleep: 'Asleep',
  startAria: 'Start keeping the computer awake',
  stopAria: 'Stop keeping the computer awake',
  captionIdle: 'Your computer is free to sleep',
  captionActive: 'Keeping your {platform} awake',
  captionInfinite: 'Keeping your {platform} awake until you stop',
  dialStart: 'start',
  dialRemaining: 'remaining',
  dialUntilStopped: 'until stopped',
  duration: 'Duration',
  endsAt: 'ends {time}',
  untilYouStop: 'until you stop',
  presets: ['15m', '30m', '1h', '2h', '∞'],
  keepDisplayTitle: 'Keep display awake',
  keepDisplayDesc: 'Stop the screen from dimming or locking',
  switchAria: 'Keep display awake',
  footer: 'Closing the window keeps StayUp in the menu bar; quitting releases the sleep lock.',
  languageAria: '切换到中文',
  platforms: { darwin: 'Mac', windows: 'PC', linux: 'computer', other: 'computer' },
};

const zh: Messages = {
  tagline: '让电脑保持清醒',
  statusAwake: '已唤醒',
  statusAsleep: '休眠中',
  startAria: '开始防止电脑休眠',
  stopAria: '停止防止电脑休眠',
  captionIdle: '电脑可以正常休眠',
  captionActive: '正在保持电脑清醒',
  captionInfinite: '正在保持电脑清醒，直到你停止',
  dialStart: '开始',
  dialRemaining: '剩余',
  dialUntilStopped: '直到停止',
  duration: '时长',
  endsAt: '{time} 结束',
  untilYouStop: '直到手动停止',
  presets: ['15分', '30分', '1小时', '2小时', '∞'],
  keepDisplayTitle: '保持屏幕常亮',
  keepDisplayDesc: '阻止屏幕变暗或自动锁定',
  switchAria: '保持屏幕常亮',
  footer: '关闭窗口后仍在菜单栏运行；退出时自动解除防休眠。',
  languageAria: 'Switch to English',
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
