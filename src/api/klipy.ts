const KLIPY_API_URL = "https://api.klipy.com/api/v1";

export const KLIPY_PAGE_SIZE = 24;

export interface KlipyGif {
  id: string;
  title: string;
  previewUrl: string;
  url: string;
}

interface KlipyMedia {
  url?: string;
}

interface KlipyFormats {
  gif?: KlipyMedia;
  webp?: KlipyMedia;
}

interface KlipyFile {
  xs?: KlipyFormats;
  sm?: KlipyFormats;
  md?: KlipyFormats;
  hd?: KlipyFormats;
}

interface KlipyGifResponse {
  id?: string | number;
  slug?: string;
  title?: string;
  file?: KlipyFile;
}

interface KlipyResponse {
  data?: {
    data?: KlipyGifResponse[];
  };
}

export const isKlipyConfigured = () => Boolean(import.meta.env.VITE_KLIPY_API_KEY?.trim());

export const getKlipyGifs = async (query: string, page: number, signal: AbortSignal): Promise<KlipyGif[]> => {
  const apiKey = import.meta.env.VITE_KLIPY_API_KEY?.trim();
  if (!apiKey) {
    throw new Error("KLIPY is not configured");
  }

  const endpoint = query.trim() ? "search" : "trending";
  const url = new URL(`${KLIPY_API_URL}/${encodeURIComponent(apiKey)}/gifs/${endpoint}`);

  url.searchParams.set("page", String(page));
  url.searchParams.set("per_page", String(KLIPY_PAGE_SIZE));
  url.searchParams.set("format_filter", "webp,gif");
  url.searchParams.set("content_filter", "high");
  
  if (query.trim()) {
    url.searchParams.set("q", query.trim());
  }

  const response = await fetch(url, {signal});
  if (!response.ok) {
    throw new Error(`KLIPY request failed with status ${response.status}`);
  }

  const result = (await response.json()) as KlipyResponse;
  return (result.data?.data ?? [])
    .map((gif, index) => {
      const url = gif.file?.md?.gif?.url ?? gif.file?.hd?.gif?.url ?? gif.file?.sm?.gif?.url;
      if (!url) return null;

      return {
        id: String(gif.id ?? gif.slug ?? `${page}-${index}`),
        title: gif.title?.trim() || gif.slug || "GIF",
        previewUrl: gif.file?.xs?.webp?.url ?? gif.file?.sm?.webp?.url ?? gif.file?.md?.webp?.url ?? url,
        url,
      };
    })
    .filter((gif): gif is KlipyGif => gif !== null);
};
