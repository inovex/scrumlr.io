import {ReactNode, useEffect, useState} from "react";
import {useTranslation} from "react-i18next";
import {useLocation, useNavigate} from "react-router";
import {ConfirmationDialog} from "components/ConfirmationDialog";
import {focusOnceDialogClosed} from "../focusOnceDialogClosed";

// root element of the administration; links within it (navigation, breadcrumb, top bar) are guarded
const ADMIN_ROOT_SELECTOR = ".admin";

type PendingLeave = {to: string; link: HTMLAnchorElement};

// a click that the browser itself handles differently (new tab, download, …) leaves the page in place
const opensElsewhere = (event: MouseEvent, link: HTMLAnchorElement) =>
  event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || (!!link.target && link.target !== "_self") || link.hasAttribute("download");

/**
 * Asks before leaving a page of the administration with unsaved changes.
 * Clicks on links within the administration (navigation, breadcrumb, top bar) to other pages of the app are held back
 * and confirmed in a dialog ("Keep editing" / "Discard changes"). Other links (mailto:, tel:, other sites) are not held back;
 * leaving the app (other sites, closing or reloading the tab) is confirmed by the browser.
 *
 * @param hasUnsavedChanges whether the page has changes that would be lost
 * @returns the dialog to render while a leave is being confirmed
 */
export const useUnsavedChangesGuard = (hasUnsavedChanges: boolean): ReactNode => {
  const {t} = useTranslation();
  const navigate = useNavigate();
  const {pathname, search} = useLocation();
  const [pendingLeave, setPendingLeave] = useState<PendingLeave | null>(null);
  // the dialog locks the focus while it is open, so the focus returns to the link once it is closed
  const [focusAfterDialog, setFocusAfterDialog] = useState<HTMLElement | null>(null);

  useEffect(() => {
    if (pendingLeave || !focusAfterDialog) return;
    focusOnceDialogClosed(() => focusAfterDialog);
    setFocusAfterDialog(null);
  }, [pendingLeave, focusAfterDialog]);

  useEffect(() => {
    if (!hasUnsavedChanges) return undefined;

    const onBeforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      // older browsers only ask when a return value is set
      event.returnValue = "";
    };

    // capture phase: runs before the click handlers of router links
    const onClick = (event: MouseEvent) => {
      if (event.defaultPrevented || !(event.target instanceof Element)) return;
      const link = event.target.closest<HTMLAnchorElement>("a[href]");
      if (!link?.closest(ADMIN_ROOT_SELECTOR) || opensElsewhere(event, link)) return;

      const url = new URL(link.href, window.location.href);
      // only pages of the app are confirmed here; a link to the current page doesn't lose anything
      const pageOfApp = (url.protocol === "http:" || url.protocol === "https:") && url.origin === window.location.origin;
      if (!pageOfApp || (url.pathname === pathname && url.search === search)) return;

      event.preventDefault();
      event.stopPropagation();
      setPendingLeave({to: `${url.pathname}${url.search}${url.hash}`, link});
    };

    window.addEventListener("beforeunload", onBeforeUnload);
    document.addEventListener("click", onClick, true);
    return () => {
      window.removeEventListener("beforeunload", onBeforeUnload);
      document.removeEventListener("click", onClick, true);
    };
  }, [hasUnsavedChanges, pathname, search]);

  if (!pendingLeave) return null;

  const keepEditing = () => {
    setPendingLeave(null);
    setFocusAfterDialog(pendingLeave.link);
  };

  const discard = () => {
    setPendingLeave(null);
    navigate(pendingLeave.to);
  };

  return (
    <ConfirmationDialog
      title={t("Admin.UnsavedChanges.title")}
      text={t("Admin.UnsavedChanges.text")}
      onAccept={discard}
      onAcceptLabel={t("Admin.UnsavedChanges.discard")}
      onDecline={keepEditing}
      onDeclineLabel={t("Admin.UnsavedChanges.keepEditing")}
    />
  );
};
