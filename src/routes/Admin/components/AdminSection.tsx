import {PropsWithChildren, useEffect, useRef} from "react";
import classNames from "classnames";
import {useTranslation} from "react-i18next";
import {getColorClassName} from "constants/colors";
import {ADMIN_SECTIONS, AdminSectionKey} from "../sections";
import "./AdminSection.scss";

type AdminSectionProps = PropsWithChildren<{section: AdminSectionKey}>;

/**
 * Frame of an administration section: heading, description and content in the style of the settings dialog.
 * The heading is focused when the section is opened, so screen readers announce the change of context.
 */
export const AdminSection = ({section, children}: AdminSectionProps) => {
  const {t} = useTranslation();
  const headingRef = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    headingRef.current?.focus();
  }, [section]);

  return (
    <section className={classNames("settings-dialog__container", "admin-section", getColorClassName(ADMIN_SECTIONS[section].color))} aria-labelledby={`admin-section-${section}`}>
      <header className="settings-dialog__header">
        <h2 id={`admin-section-${section}`} className="settings-dialog__header-text admin-section__title" tabIndex={-1} ref={headingRef}>
          {t(`Admin.${section}.title`)}
        </h2>
      </header>
      <p className="admin-section__description">{t(`Admin.${section}.description`)}</p>
      <div className="admin-section__content">{children}</div>
    </section>
  );
};
