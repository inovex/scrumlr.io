import {PropsWithChildren, ReactNode} from "react";
import {useTranslation} from "react-i18next";
import {AdminSectionKey} from "../sections";
import {AdminPageHeader} from "./AdminPageHeader";
import {AdminLiveRegionProvider} from "./AdminLiveRegion";
import "./AdminSection.scss";

type AdminSectionProps = PropsWithChildren<{
  section: AdminSectionKey;
  // e.g. the primary action of the section, shown in the page header
  actions?: ReactNode;
}>;

/**
 * Page of an administration section: page header with the section title as the only top level heading,
 * the content (cards) and the one live region of the page that announces save results.
 */
export const AdminSection = ({section, actions, children}: AdminSectionProps) => {
  const {t} = useTranslation();

  return (
    <AdminLiveRegionProvider>
      <section className="admin-section" aria-labelledby={`admin-section-${section}`}>
        <AdminPageHeader title={t(`Admin.${section}.title`)} description={t(`Admin.${section}.description`)} actions={actions} titleId={`admin-section-${section}`} />
        <div className="admin-section__content">{children}</div>
      </section>
    </AdminLiveRegionProvider>
  );
};
