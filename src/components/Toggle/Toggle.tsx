import classNames from "classnames";
import "./Toggle.scss";
import {FC} from "react";

type ToggleProps = {
  /**
   * Additional CSS classes.
   */
  className?: string;

  /**
   * Disable the toggle. A disabled toggle keeps showing whether it is on or off.
   */
  disabled?: boolean;

  active: boolean;
};

export const Toggle: FC<ToggleProps> = (props) => (
  <div
    className={classNames("toggle", {"toggle--active": props.active, "toggle--disabled": props.disabled}, props.className)}
    // the on/off state does not depend on `disabled`, so a locked toggle that is on never looks off
    data-state={props.active ? "on" : "off"}
  />
);
