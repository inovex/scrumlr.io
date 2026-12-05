import {useTranslation} from "react-i18next";
import {Link, useLocation} from "react-router";
import {ScrumlrLogo} from "components/ScrumlrLogo/ScrumlrLogo";
import {UserPill} from "components/UserPill/UserPill";
import {ArrowLeftIcon} from "components/Icon";
import {withCurrentLanguageQuery} from "i18n/url";
import {TranslationKey} from "utils/i18n";
import {ADMIN_BASE_PATH, ADMIN_SECTIONS, AdminSectionConfig, adminSectionPath} from "../sections";
import "./AdminTopBar.scss";

type Crumb = {label: string; to?: string};

// title of a page below a section, e.g. the template editor; gets the parts of the path below the section
const SUB_PAGE_TITLES: Partial<Record<AdminSectionConfig["key"], (subPath: string, ...deeper: string[]) => TranslationKey | undefined>> = {
  Providers: () => "Admin.Providers.Form.crumb",
  Templates: (subPath) => (subPath === "new" ? "Admin.Templates.createTitle" : "Admin.Templates.editTitle"),
  Administrators: (subPath) => (subPath === "new" ? "Admin.Administrators.addTitle" : undefined),
  AuditLog: () => "Admin.AuditLog.Entry.title",
  // the page of a person (`users/:id`) and the page to delete them (`users/:id/delete`)
  UsersData: (_id, page) => (page === "delete" ? "Admin.UsersData.deleteCrumb" : "Admin.UsersData.personCrumb"),
};

/**
 * Top bar of the administration: logo, breadcrumb of the current page, a way back to the boards and the own user.
 * The breadcrumb is a navigation, not a heading, so the page title stays the only top level heading.
 */
export const AdminTopBar = () => {
  const {t} = useTranslation();
  const {pathname} = useLocation();

  const [sectionPath, ...subPath] = pathname.slice(ADMIN_BASE_PATH.length).split("/").filter(Boolean);
  const section = Object.values(ADMIN_SECTIONS).find((candidate) => candidate.path === sectionPath);
  const subPageTitle = section && subPath.length > 0 ? SUB_PAGE_TITLES[section.key]?.(subPath[0], ...subPath.slice(1)) : undefined;

  const crumbs: Crumb[] = [{label: t("Admin.title"), to: ADMIN_BASE_PATH}];
  if (section) {
    crumbs.push({label: t(`Admin.${section.key}.title`), to: adminSectionPath(section)});
  }
  // the deletion page of a person lies below the page of the person
  if (section?.key === "UsersData" && subPath.length > 1) {
    crumbs.push({label: t("Admin.UsersData.personCrumb"), to: `${adminSectionPath(section)}/${subPath[0]}`});
  }
  if (subPageTitle) {
    crumbs.push({label: t(subPageTitle)});
  }

  return (
    <header className="admin-topbar">
      <a className="admin-topbar__logo" href={withCurrentLanguageQuery("")} aria-label={t("BoardHeader.returnToHomepage")}>
        <ScrumlrLogo />
      </a>
      <span className="admin-topbar__divider" aria-hidden />
      <nav className="admin-topbar__breadcrumb" aria-label={t("Admin.TopBar.breadcrumb")}>
        <ol className="admin-topbar__crumbs">
          {crumbs.map((crumb, index) => {
            const current = index === crumbs.length - 1;
            return (
              <li key={crumb.label} className="admin-topbar__crumb">
                {current ? (
                  <span aria-current="page" className="admin-topbar__crumb-current">
                    {crumb.label}
                  </span>
                ) : (
                  <Link to={crumb.to!} className="admin-topbar__crumb-link">
                    {crumb.label}
                  </Link>
                )}
              </li>
            );
          })}
        </ol>
      </nav>
      <div className="admin-topbar__actions">
        <Link to="/boards" className="admin-topbar__back">
          <ArrowLeftIcon className="admin-topbar__back-icon" aria-hidden />
          <span className="admin-topbar__back-label">{t("Admin.backToBoards")}</span>
        </Link>
        {/* the profile settings live below the boards overview */}
        <UserPill className="admin-topbar__user" locationPrefix="/boards/templates" />
      </div>
    </header>
  );
};
