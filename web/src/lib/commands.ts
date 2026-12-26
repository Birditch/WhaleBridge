// The commands the pages spell out.
const OFFICIAL = 'https://bridge.birditch.net'

export const installCommand = (origin: string): string => `curl -fsSL ${origin}/install.sh | sh`

/** The program signs in to the official address unless it is told another one. */
export const loginCommand = (origin: string): string =>
  'whale login' + (origin === OFFICIAL ? '' : ' --hub ' + origin)

export const ADD = [
  'whale service add orca',
  'whale service add ssh',
  'whale service add web 3000',
  'whale service add tcp 5432 --name db',
] as const
