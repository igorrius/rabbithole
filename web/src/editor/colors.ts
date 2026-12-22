/**
 * Light or dark as the editor is, which may differ from the system. The light colors of
 * theme.css are behind a media query; it is made to match always or never.
 */
export function setColors(light: boolean, sheets: Iterable<CSSStyleSheet> = document.styleSheets): void {
  for (const sheet of sheets) {
    for (const rule of sheet.cssRules) {
      if (!("media" in rule)) continue;
      const media = rule.media as MediaList;
      if (media.mediaText.includes("prefers-color-scheme")) ours.add(media);
    }
  }
  for (const media of ours) media.mediaText = light ? "all" : "not all";
}
const ours = new Set<MediaList>();
