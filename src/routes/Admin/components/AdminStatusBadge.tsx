import {ComponentType, ReactElement, SVGProps} from "react";
import classNames from "classnames";
import {LockClosedIcon} from "components/Icon";
import "./AdminStatusBadge.scss";

export type AdminStatusBadgeVariant = "neutral" | "success" | "warning" | "danger" | "locked";

type AdminStatusBadgeProps = {
  variant?: AdminStatusBadgeVariant;
  // the text always carries the meaning, the color only supports it
  children: string;
  icon?: ComponentType<SVGProps<SVGSVGElement>>;
  className?: string;
};

/** Small inline status label with text, e.g. "Active", "Deployment" or "1 problem". */
export const AdminStatusBadge = ({variant = "neutral", children, icon, className}: AdminStatusBadgeProps): ReactElement => {
  const Icon = icon ?? (variant === "locked" ? LockClosedIcon : undefined);
  return (
    <span className={classNames("admin-status-badge", `admin-status-badge--${variant}`, className)}>
      {Icon && <Icon className="admin-status-badge__icon" aria-hidden />}
      {children}
    </span>
  );
};
