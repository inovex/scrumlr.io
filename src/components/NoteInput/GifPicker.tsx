import {useEffect, useId, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import {CloseIcon, GifIcon} from "components/Icon";
import {getKlipyGifs, isKlipyConfigured, KLIPY_PAGE_SIZE, type KlipyGif} from "api/klipy";

interface GifPickerProps {
  disabled: boolean;
  onSelect: (url: string) => void;
}

export const GifPicker = ({disabled, onSelect}: GifPickerProps) => {
  const {t} = useTranslation();

  const pickerId = useId();
  const pickerRef = useRef<HTMLDivElement>(null);
  const moreRequestRef = useRef<AbortController | null>(null);

  const [isOpen, setIsOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");
  const [gifs, setGifs] = useState<KlipyGif[]>([]);
  const [page, setPage] = useState(1);
  const [hasMore, setHasMore] = useState(false);
  const [isLoading, setIsLoading] = useState(false);
  const [isLoadingMore, setIsLoadingMore] = useState(false);
  const [hasError, setHasError] = useState(false);
  const [hasMoreError, setHasMoreError] = useState(false);

  const closePicker = () => {
    setIsOpen(false);
    setQuery("");
    setDebouncedQuery("");
  };

  useEffect(() => {
    const timeout = window.setTimeout(() => setDebouncedQuery(query.trim()), 250);
    return () => window.clearTimeout(timeout);
  }, [query]);

  useEffect(() => {
    if (!isOpen) return;

    const controller = new AbortController();
    moreRequestRef.current?.abort();
    setHasMoreError(false);
    setGifs([]);
    setPage(1);
    setHasMore(false);
    setHasError(false);

    if (!isKlipyConfigured()) {
      setIsLoading(false);
      setHasError(true);
      return () => {
        controller.abort();
        moreRequestRef.current?.abort();
      };
    }

    setIsLoading(true);
    getKlipyGifs(debouncedQuery, 1, controller.signal)
      .then((results) => {
        setGifs(results);
        setHasMore(results.length === KLIPY_PAGE_SIZE);
      })
      .catch(() => {
        if (!controller.signal.aborted) setHasError(true);
      })
      .finally(() => {
        if (!controller.signal.aborted) setIsLoading(false);
      });

    return () => controller.abort();
  }, [debouncedQuery, isOpen]);

  useEffect(() => {
    if (!isOpen) return;

    const handlePointerDown = (event: PointerEvent) => {
      if (event.target instanceof Node && !pickerRef.current?.contains(event.target)) {
        closePicker();
      }
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") closePicker();
    };

    document.addEventListener("pointerdown", handlePointerDown);
    document.addEventListener("keydown", handleKeyDown);

    return () => {
      document.removeEventListener("pointerdown", handlePointerDown);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [isOpen]);

  useEffect(
    () => () => {
      moreRequestRef.current?.abort();
    },
    []
  );

  const loadMore = async () => {
    if (!hasMore || isLoadingMore) return;

    const controller = new AbortController();
    moreRequestRef.current = controller;
    setIsLoadingMore(true);
    setHasMoreError(false);

    try {
      const nextPage = page + 1;
      const results = await getKlipyGifs(debouncedQuery, nextPage, controller.signal);

      setGifs((current) => [...current, ...results]);
      setPage(nextPage);
      setHasMore(results.length === KLIPY_PAGE_SIZE);
    } catch {
      if (!controller.signal.aborted) setHasMoreError(true);
    } finally {
      if (!controller.signal.aborted) setIsLoadingMore(false);
    }
  };

  const selectGif = (gif: KlipyGif) => {
    onSelect(gif.url);
    closePicker();
  };

  return (
    <div className="note-input__gif-picker" ref={pickerRef}>
      <button
        type="button"
        className="note-input__gif-button"
        disabled={disabled}
        aria-label={t("NoteInput.gifPickerTitle")}
        aria-haspopup="dialog"
        aria-expanded={isOpen}
        aria-controls={pickerId}
        title={t("NoteInput.gifPickerTitle")}
        onClick={() => (isOpen ? closePicker() : setIsOpen(true))}
      >
        <GifIcon className="note-input__icon--gif" />
      </button>
      {isOpen && (
        <section className="note-input__gif-panel" id={pickerId} role="dialog" aria-label={t("NoteInput.gifPickerTitle")}>
          <header className="note-input__gif-header">
            <div>
              <h2>{debouncedQuery ? t("NoteInput.gifSearchResults") : t("NoteInput.gifTrending")}</h2>
              <span>{t("NoteInput.gifAttribution")}</span>
            </div>
            <button type="button" className="note-input__gif-close" aria-label={t("NoteInput.closeGifPicker")} onClick={closePicker}>
              <CloseIcon />
            </button>
          </header>
          <div className="note-input__gif-search">
            <input
              data-clarity-mask="True"
              type="search"
              value={query}
              placeholder="Search KLIPY"
              aria-label={t("NoteInput.searchGifs")}
              autoFocus
              onChange={(event) => setQuery(event.currentTarget.value)}
              onKeyDown={(event) => {
                if (event.key === "Enter") event.preventDefault();
              }}
            />
            {query && (
              <button type="button" aria-label={t("NoteInput.clearGifSearch")} onClick={() => setQuery("")}>
                <CloseIcon />
              </button>
            )}
          </div>
          {hasError ? (
            <p className="note-input__gif-message note-input__gif-message--error" role="status">
              {isKlipyConfigured() ? t("NoteInput.gifLoadError") : t("NoteInput.gifMissingApiKey")}
            </p>
          ) : (
            <>
              <div className="note-input__gif-results" aria-live="polite" aria-busy={isLoading}>
                {isLoading && <p className="note-input__gif-message">{t("NoteInput.gifLoading")}</p>}
                {!isLoading && gifs.length === 0 && <p className="note-input__gif-message">{t("NoteInput.gifNoResults")}</p>}
                {gifs.map((gif) => (
                  <button
                    className="note-input__gif-result"
                    key={gif.id}
                    type="button"
                    title={gif.title}
                    aria-label={gif.title}
                    onClick={() => selectGif(gif)}
                  >
                    <img src={gif.previewUrl} alt="" loading="lazy" decoding="async" />
                  </button>
                ))}
              </div>
              {hasMoreError && <p className="note-input__gif-message note-input__gif-message--error">{t("NoteInput.gifLoadError")}</p>}
              {hasMore && (
                <button type="button" className="note-input__gif-more" disabled={isLoadingMore} onClick={loadMore}>
                  {isLoadingMore ? t("NoteInput.gifLoading") : t("NoteInput.gifLoadMore")}
                </button>
              )}
            </>
          )}
        </section>
      )}
    </div>
  );
};
