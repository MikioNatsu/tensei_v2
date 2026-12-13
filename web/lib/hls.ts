"use client";

/**
 * Plays an HLS (or plain mp4) URL in a video element: native HLS on Safari,
 * hls.js elsewhere. Returns a cleanup function.
 */
export function attachStream(video: HTMLVideoElement, url: string, onFatal: () => void): () => void {
  if (!/\.m3u8(\?|$)/.test(url) || video.canPlayType("application/vnd.apple.mpegurl")) {
    video.src = url;
    return () => {
      video.removeAttribute("src");
      video.load();
    };
  }
  let destroy = () => {};
  let cancelled = false;
  import("hls.js").then(({ default: Hls }) => {
    if (cancelled) return;
    if (!Hls.isSupported()) {
      onFatal();
      return;
    }
    const hls = new Hls({ capLevelToPlayerSize: true });
    hls.on(Hls.Events.ERROR, (_, data) => data.fatal && onFatal());
    hls.loadSource(url);
    hls.attachMedia(video);
    destroy = () => hls.destroy();
  });
  return () => {
    cancelled = true;
    destroy();
  };
}
