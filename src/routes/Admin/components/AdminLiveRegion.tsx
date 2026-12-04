import {createContext, PropsWithChildren, ReactElement, useCallback, useContext, useMemo, useState} from "react";
import "./AdminLiveRegion.scss";

type Announce = (message: string) => void;

const AdminLiveRegionContext = createContext<Announce | null>(null);

/**
 * Provides the one polite live region of an administration page, which announces the results of save operations.
 * Nested providers reuse the outer region, so a page never has more than one.
 */
export const AdminLiveRegionProvider = ({children}: PropsWithChildren): ReactElement => {
  const outer = useContext(AdminLiveRegionContext);
  // every announcement is counted, so a repeated message still changes the region and is announced again
  const [announcement, setAnnouncement] = useState({message: "", count: 0});

  const announce = useCallback<Announce>((message) => setAnnouncement((previous) => ({message, count: previous.count + 1})), []);
  const value = useMemo(() => outer ?? announce, [outer, announce]);

  if (outer) {
    return <>{children}</>;
  }

  return (
    <AdminLiveRegionContext.Provider value={value}>
      {children}
      <div className="admin-visually-hidden" aria-live="polite" aria-atomic="true">
        {/* a new element per announcement, and a different trailing (invisible) space for repeated messages */}
        <span key={announcement.count}>
          {announcement.message}
          {announcement.count % 2 === 1 ? "\u00a0" : ""}
        </span>
      </div>
    </AdminLiveRegionContext.Provider>
  );
};

/** Announces a message in the live region of the page; does nothing outside of a page. */
export const useAdminAnnounce = (): Announce => {
  const announce = useContext(AdminLiveRegionContext);
  return announce ?? (() => {});
};
