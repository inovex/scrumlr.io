import classNames from "classnames";
import {useTranslation} from "react-i18next";
import {Link, Navigate, NavLink, Route, Routes} from "react-router";
import {HeaderBar} from "components/HeaderBar";
import {ArrowLeftIcon} from "components/Icon";
import {getColorClassName} from "constants/colors";
import {AdminSection} from "./components/AdminSection";
import {Access} from "./sections/Access/Access";
import {Providers} from "./sections/Providers/Providers";
import {ADMIN_BASE_PATH, ADMIN_SECTIONS, AdminSectionConfig} from "./sections";
import "./Admin.scss";

const sectionPath = (section: AdminSectionConfig) => `${ADMIN_BASE_PATH}/${section.path}`;
const DEFAULT_SECTION_PATH = sectionPath(ADMIN_SECTIONS.Access);

/**
 * Administration page of the instance (`/admin/*`) with a navigation of all sections.
 * Access is checked by the surrounding route guards.
 */
export const Admin = () => {
  const {t} = useTranslation();

  return (
    <div className="admin">
      {/* the profile settings live below the boards overview */}
      <HeaderBar renderTitle={() => t("Admin.title")} locationPrefix="/boards/templates" />
      <h1 className="admin__title">{t("Admin.title")}</h1>
      <div className="admin__body">
        <aside className="settings-dialog__sidebar admin__sidebar">
          <Link to="/boards" className="admin__back-link">
            <ArrowLeftIcon aria-hidden />
            {t("Admin.backToBoards")}
          </Link>
          <nav className="settings-dialog__navigation" aria-label={t("Admin.title")}>
            {Object.values(ADMIN_SECTIONS).map((section) => {
              const Icon = section.icon;
              return (
                <NavLink
                  key={section.key}
                  to={sectionPath(section)}
                  className={({isActive}) => classNames("navigation__item", {"navigation__item--active": isActive}, getColorClassName(section.color))}
                >
                  <Icon className="navigation-item__icon" aria-hidden />
                  <div className="navigation-item__content">
                    <p className="navigation-item__name">{t(`Admin.${section.key}.title`)}</p>
                    <p className="navigation-item__description">{t(`Admin.${section.key}.menuDescription`)}</p>
                  </div>
                </NavLink>
              );
            })}
          </nav>
        </aside>
        <main className="admin__content">
          <Routes>
            <Route path={ADMIN_SECTIONS.Access.path} element={<Access />} />
            <Route path={ADMIN_SECTIONS.Providers.path} element={<Providers />} />
            <Route
              path={ADMIN_SECTIONS.BoardDefaults.path}
              element={
                <AdminSection section="BoardDefaults">
                  <p className="admin-section__hint">{t("Admin.comingSoon")}</p>
                </AdminSection>
              }
            />
            <Route
              path={ADMIN_SECTIONS.Templates.path}
              element={
                <AdminSection section="Templates">
                  <p className="admin-section__hint">{t("Admin.comingSoon")}</p>
                </AdminSection>
              }
            />
            <Route path="*" element={<Navigate to={DEFAULT_SECTION_PATH} replace />} />
          </Routes>
        </main>
      </div>
    </div>
  );
};
