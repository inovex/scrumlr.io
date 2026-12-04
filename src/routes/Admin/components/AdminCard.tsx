import {PropsWithChildren, ReactNode} from "react";
import classNames from "classnames";
import "./AdminCard.scss";

type AdminCardProps = PropsWithChildren<{
  className?: string;
  // optional head of the card, separated from the rows by a line
  title?: ReactNode;
  description?: ReactNode;
}>;

/** Surface of the administration with a 1 px border; its rows are separated by lines. */
export const AdminCard = ({className, title, description, children}: AdminCardProps) => (
  <div className={classNames("admin-card", className)}>
    {(title || description) && (
      <div className="admin-card__head">
        {title && <h2 className="admin-card__title">{title}</h2>}
        {description && <p className="admin-card__description">{description}</p>}
      </div>
    )}
    {children}
  </div>
);
