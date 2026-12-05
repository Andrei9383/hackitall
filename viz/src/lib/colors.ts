// Colour follows the strategy, never its rank (dataviz rule): a fixed slot per strategy family, everyone else grey.
// Slots are the validated categorical palette, dark-surface steps, in its CVD-safe order: us first, then the four
// rivals that matter most (the bots other teams' agents would write), their v3s last. The 9th+ strategy folds into "others".

export const PALETTE = ['#338ced', '#e76624', '#00a888', '#d28e05', '#e24d8b', '#0aac23', '#9887ef', '#eb6263']
export const OTHER = '#6b6f76'

const FIXED: [RegExp, number][] = [
  [/^spice$/, 0],
  [/^vanilla-gemini-v2/, 1],
  [/^vanilla-opus-v2/, 2],
  [/^vanilla-gemini$/, 3],
  [/^vanilla-opus$/, 4],
  [/^spice@/, 5], // spice with a parameter file (tuned variants)
  [/^vanilla-gemini-v3/, 6],
  [/^vanilla-opus-v3/, 7],
]

export function base(strategy: string) {
  return strategy.replace(/-\d+$/, '')
}

export function strategyColor(strategy: string): string {
  const s = base(strategy)
  for (const [re, i] of FIXED) if (re.test(s)) return PALETTE[i]
  return OTHER
}

export function isKey(strategy: string) {
  return strategyColor(strategy) !== OTHER
}

export function isUs(strategy: string) {
  return /^spice(@|$)/.test(base(strategy))
}

/** Legend entries: the fixed families, then "others". */
export const LEGEND: { label: string; color: string }[] = [
  { label: 'spice (us)', color: PALETTE[0] },
  { label: 'vanilla-gemini-v2', color: PALETTE[1] },
  { label: 'vanilla-opus-v2', color: PALETTE[2] },
  { label: 'vanilla-gemini', color: PALETTE[3] },
  { label: 'vanilla-opus', color: PALETTE[4] },
  { label: 'spice@params (tuned)', color: PALETTE[5] },
  { label: 'vanilla-gemini-v3', color: PALETTE[6] },
  { label: 'vanilla-opus-v3', color: PALETTE[7] },
  { label: 'everyone else', color: OTHER },
]

/** Sequential blue (light → dark on a dark surface reads as low → high: dim to bright). */
const SEQ = ['#0e3d7e', '#0f4a96', '#1757ac', '#1b64be', '#2370cd', '#257de0', '#338ced', '#519ced', '#6aabf1', '#84b9f3', '#9dc8f7']
export function sequential(t: number) {
  if (!Number.isFinite(t)) return '#262626'
  const i = Math.max(0, Math.min(SEQ.length - 1, Math.round(t * (SEQ.length - 1))))
  return SEQ[i]
}
