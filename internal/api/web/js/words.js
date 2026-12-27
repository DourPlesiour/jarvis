// The same interface on Windows and Mac: only a few words differ. Jarvis's own
// sentences are translated before your data is put into them, so a file called
// "Windows.pdf" keeps its name.
export const isMac = /Mac/.test(navigator.platform || '') && !/iPhone|iPad/.test(navigator.userAgent);

const SWAP = [
  [/Start menu/g, 'Applications folder'],
  [/Windows' Known Folders, the registry/g, 'your folders, your apps'],
  [/Show in Explorer/g, 'Show in Finder'],
  [/(the )?Windows Recycle Bin/g, (_, t) => (t ? 'the Trash' : 'Trash')],
  [/Recycle Bin/g, 'Trash'],
  [/Windows Safety Guard/g, 'Safety Guard'],
  [/Windows Firewall/g, 'the Mac firewall'],
  [/Windows Settings/g, 'System Settings'],
  [/Windows, Program Files/g, 'macOS, Applications'],
  [/Windows, System32, WinSxS, boot and recovery files/g, 'System, Library/Apple and the hidden Unix folders'],
  [/sign in to Windows/g, 'sign in to this Mac'],
  [/Task Manager/g, 'Activity Monitor'],
  [/in the (system )?tray/g, 'in the background'],
  [/\bWindows\b/g, 'macOS'],
  [/\bPC\b/g, 'Mac'],
];

/** Jarvis's own text in the words of this computer: os('…') or os`… ${value} …`. */
export function os(text, ...values) {
  if (Array.isArray(text)) return text.map((t, i) => os(t) + (i < values.length ? values[i] : '')).join('');
  if (!isMac || typeof text !== 'string') return text;
  return SWAP.reduce((s, [a, b]) => s.replace(a, b), text);
}

/** Wraps the html tag so the fixed parts of every page are translated once. */
export function localTag(tag) {
  if (!isMac) return tag;
  const seen = new WeakMap();
  return (parts, ...values) => {
    let t = seen.get(parts);
    if (!t) { t = parts.map(os); seen.set(parts, t); }
    return tag(t, ...values);
  };
}
