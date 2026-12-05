import {PropsWithChildren, ReactNode} from "react";
import classNames from "classnames";
import "./AdminCard.scss";

type AdminCardProps = PropsWithChildren<{
  className?: string;
  // optional head of the card, separated from the rows by a line
  title?: ReactNode;
  description?: ReactNode;
  // id of the title; the card is then a region named by its title, e.g. to find it as a landmark
  titleId?: string;
  // the title can be focused by scripts, e.g. to lead to a result that replaced a form
  focusableTitle?: boolean;
}>;

/** Surface of the administration with a 1 px border; its rows are separated by lines. */
export const AdminCard = ({className, title, description, titleId, focusableTitle, children}: AdminCardProps) => {
  const head = (title || description) && (
    <div className="admin-card__head">
      {title && (
        <h2 id={titleId} className="admin-card__title" tabIndex={focusableTitle ? -1 : undefined}>
          {title}
        </h2>
      )}
      {description && <p className="admin-card__description">{description}</p>}
    </div>
  );

  if (titleId && title) {
    return (
      <section className={classNames("admin-card", className)} aria-labelledby={titleId}>
        {head}
        {children}
      </section>
    );
  }

  return (
    <div className={classNames("admin-card", className)}>
      {head}
      {children}
    </div>
  );
};
