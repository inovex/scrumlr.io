import {ReactElement, ReactNode, useEffect, useRef} from "react";
import "./AdminPageHeader.scss";

export type AdminPageHeaderProps = {
  title: string;
  description?: string;
  // e.g. the primary action of the page
  actions?: ReactNode;
  // id of the heading, e.g. to label the page by it
  titleId?: string;
};

/**
 * Head of an administration page with its title as the only top level heading of the page.
 * The heading is focused when the page is opened, so screen readers announce the change of context.
 */
export const AdminPageHeader = ({title, description, actions, titleId}: AdminPageHeaderProps): ReactElement => {
  const headingRef = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    headingRef.current?.focus();
  }, []);

  return (
    <header className="admin-page-header">
      <div className="admin-page-header__text">
        <h1 id={titleId} className="admin-page-header__title" tabIndex={-1} ref={headingRef}>
          {title}
        </h1>
        {description && <p className="admin-page-header__description">{description}</p>}
      </div>
      {actions && <div className="admin-page-header__actions">{actions}</div>}
    </header>
  );
};
