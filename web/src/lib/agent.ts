// Which browser on which system, from the line a browser introduces itself with. That line names other
// browsers as well, for old reasons, so the order here matters.
const BROWSERS: [RegExp, string][] = [
  [/\bMicroMessenger\/(\d+)/, 'WeChat'],
  [/\bEdg(?:e|A|iOS)?\/(\d+)/, 'Edge'],
  [/\b(?:OPR|Opera)\/(\d+)/, 'Opera'],
  [/\bSamsungBrowser\/(\d+)/, 'Samsung Internet'],
  [/\b(?:Firefox|FxiOS)\/(\d+)/, 'Firefox'],
  [/\b(?:Chrome|CriOS)\/(\d+)/, 'Chrome'],
  [/\bVersion\/(\d+)[\d.]* .*\bSafari\//, 'Safari'],
]
const SYSTEMS: [RegExp, string][] = [
  [/\biPhone\b/, 'iPhone'],
  [/\biPad\b/, 'iPad'],
  [/\bAndroid\b/, 'Android'],
  [/\bWindows\b/, 'Windows'],
  [/\bMac OS X\b|\bMacintosh\b/, 'macOS'],
  [/\bCrOS\b/, 'ChromeOS'],
  [/\bLinux\b/, 'Linux'],
]

/** Such as "Chrome 143 · macOS", or nothing when the line is no browser's. */
export function browserOf(agent: string): string {
  const found = BROWSERS.map(([is, name]) => [is.exec(agent)?.[1], name]).find(([v]) => v)
  const system = SYSTEMS.find(([is]) => is.test(agent))?.[1]
  return [found && `${found[1]} ${found[0]}`, system].filter(Boolean).join(' · ')
}
