import {useEffect, useRef} from "react";
import {useTranslation} from "react-i18next";
import {NavLink, useLocation} from "react-router";
import {useAppSelector} from "store";
import {WarningIcon} from "components/Icon";
import {ADMIN_SECTION_GROUPS, ADMIN_SECTIONS, AdminSectionConfig, adminSectionPath} from "../sections";
import {AdminStatusBadge} from "./AdminStatusBadge";
import "./AdminNavigation.scss";

/**
 * Navigation of the administration, grouped by task. A sidebar on large screens and a horizontal bar of links
 * on small screens (no tabs, so screen readers don't expect arrow key navigation).
 * The sign-in providers show a warning when an enabled provider does not work.
 */
export const AdminNavigation = () => {
  const {t} = useTranslation();
  const {pathname} = useLocation();
  const navRef = useRef<HTMLElement>(null);
  const brokenProviders = useAppSelector((state) => state.instanceSettings.providers.items.filter((provider) => provider.enabled && provider.status === "ERROR").length);

  // keep the current section visible in the horizontal bar on small screens
  useEffect(() => {
    const nav = navRef.current;
    if (!nav || nav.scrollWidth <= nav.clientWidth) return;
    nav.querySelector<HTMLElement>('[aria-current="page"]')?.scrollIntoView?.({block: "nearest", inline: "center"});
  }, [pathname]);

  const renderLink = (section: AdminSectionConfig) => {
    const Icon = section.icon;
    const problems = section.key === "Providers" ? brokenProviders : 0;
    return (
      <li key={section.key} className="admin-nav__item">
        <NavLink to={adminSectionPath(section)} className="admin-nav__link">
          <Icon className="admin-nav__icon" aria-hidden />
          <span className="admin-nav__label">{t(`Admin.${section.key}.title`)}</span>
          {problems > 0 && (
            <AdminStatusBadge variant="warning" icon={WarningIcon} className="admin-nav__badge">
              {t("Admin.Navigation.problem", {count: problems})}
            </AdminStatusBadge>
          )}
        </NavLink>
      </li>
    );
  };

  return (
    <nav className="admin-nav" aria-label={t("Admin.title")} ref={navRef}>
      {ADMIN_SECTION_GROUPS.map((group) => {
        const labelId = `admin-nav-group-${group}`;
        return (
          <div key={group} role="group" aria-labelledby={labelId} className="admin-nav__group">
            <span id={labelId} className="admin-nav__group-label">
              {t(`Admin.Navigation.${group}`)}
            </span>
            <ul className="admin-nav__list">
              {Object.values(ADMIN_SECTIONS)
                .filter((section) => section.group === group)
                .map(renderLink)}
            </ul>
          </div>
        );
      })}
    </nav>
  );
};
