import {getKlipyGifs, isKlipyConfigured} from "api/klipy";

const fetchMock = vi.fn<typeof fetch>();

describe("KLIPY API", () => {
  beforeEach(() => {
    vi.stubEnv("VITE_KLIPY_API_KEY", "test-key");
    vi.stubGlobal("fetch", fetchMock);
    fetchMock.mockReset();
  });

  afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
  });

  test("fetches a small trending page and maps preview and original media URLs", async () => {
    fetchMock.mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          data: {
            data: [
              {
                id: 123,
                title: "Hello",
                file: {
                  xs: {webp: {url: "https://static.klipy.com/preview.webp"}},
                  md: {gif: {url: "https://static.klipy.com/hello.gif"}},
                },
              },
            ],
          },
        })
      )
    );

    const gifs = await getKlipyGifs("", 1, new AbortController().signal);
    const requestedUrl = new URL(String(fetchMock.mock.calls[0][0]));

    expect(requestedUrl.pathname).toBe("/api/v1/test-key/gifs/trending");
    expect(requestedUrl.searchParams.get("per_page")).toBe("24");
    expect(requestedUrl.searchParams.get("content_filter")).toBe("high");
    expect(gifs).toEqual([
      {
        id: "123",
        title: "Hello",
        previewUrl: "https://static.klipy.com/preview.webp",
        url: "https://static.klipy.com/hello.gif",
      },
    ]);
  });

  test("searches with the query and requested page", async () => {
    fetchMock.mockResolvedValueOnce(new Response(JSON.stringify({data: {data: []}})));

    await getKlipyGifs("happy cat", 2, new AbortController().signal);
    const requestedUrl = new URL(String(fetchMock.mock.calls[0][0]));

    expect(requestedUrl.pathname).toBe("/api/v1/test-key/gifs/search");
    expect(requestedUrl.searchParams.get("q")).toBe("happy cat");
    expect(requestedUrl.searchParams.get("page")).toBe("2");
  });

  test("reports missing configuration without making a request", async () => {
    vi.stubEnv("VITE_KLIPY_API_KEY", "");

    expect(isKlipyConfigured()).toBe(false);
    await expect(getKlipyGifs("", 1, new AbortController().signal)).rejects.toThrow("KLIPY is not configured");
    expect(fetchMock).not.toHaveBeenCalled();
  });
});
