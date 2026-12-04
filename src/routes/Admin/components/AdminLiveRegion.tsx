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
  const [message, setMessage] = useState("");

  const announce = useCallback<Announce>((next) => setMessage(next), []);
  const value = useMemo(() => outer ?? announce, [outer, announce]);

  if (outer) {
    return <>{children}</>;
  }

  return (
    <AdminLiveRegionContext.Provider value={value}>
      {children}
      <div className="admin-visually-hidden" aria-live="polite" aria-atomic="true">
        {message}
      </div>
    </AdminLiveRegionContext.Provider>
  );
};

/** Announces a message in the live region of the page; does nothing outside of a page. */
export const useAdminAnnounce = (): Announce => {
  const announce = useContext(AdminLiveRegionContext);
  return announce ?? (() => {});
};
