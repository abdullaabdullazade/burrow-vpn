// Burrow: links point at the project repository instead of the Mullvad website.
// Only these URLs may be opened from the app (see main/index.ts).
const repo = 'https://github.com/abdullaabdullazade/burrow-vpn';

export const urls = {
  purchase: `${repo}#setup`,
  faq: `${repo}#good-to-know`,
  privacyGuide: `${repo}#readme`,
  download: `${repo}/releases/`,
  lanShare: `${repo}#good-to-know`,
} as const;

type BaseUrl = (typeof urls)[keyof typeof urls];
type ExtendedBaseUrl = `${BaseUrl}${string}`;
export type Url = BaseUrl | ExtendedBaseUrl;
