import {FC, useCallback} from "react";
import classNames from "classnames";
import {useTranslation} from "react-i18next";
import {animated, Transition} from "@react-spring/web";
import {dialogTransitionConfig} from "utils/transitionConfig";
import {Portal} from "components/Portal";
import {CloseIcon, WarningIcon} from "components/Icon";
import "./ConfirmationDialog.scss";

type CheckboxConfig = {
  label: string;
  checked?: boolean;
  onChange?: (checked: boolean) => void;
  showError?: boolean;
};

type ConfirmationDialogProps = {
  title: string;
  onAccept: () => void;
  onAcceptLabel?: string;
  onDecline: () => void;
  onDeclineLabel?: string;
  onExtraOption?: () => void;
  onExtraOptionLabel?: string;
  icon?: React.FunctionComponent<React.SVGProps<SVGSVGElement>>;
  warning?: boolean;
  // "danger": the accept button confirms a destructive action and is shown in the danger color (light and dark theme)
  variant?: "default" | "danger";
  // button focused when the dialog opens, e.g. "decline" for destructive actions; by default no button is focused
  initialFocus?: "decline";
  text?: string;
  items?: string;
  textAfterItems?: string;
  className?: string;
  checkbox?: CheckboxConfig;
};

export const ConfirmationDialog: FC<ConfirmationDialogProps> = (props) => {
  const {t} = useTranslation();
  const danger = props.variant === "danger";
  // next to a destructive action, the other choices are neutral
  const otherButtonClassName = classNames("confirmation-dialog__button", "confirmation-dialog__button--decline", {"confirmation-dialog__button--neutral": danger});
  const focusOnMount = useCallback((element: HTMLButtonElement | null) => element?.focus(), []);

  return (
    <Portal onClose={props.onDecline} align="center" backdrop="blur">
      <Transition {...dialogTransitionConfig}>
        {(styles) => (
          <animated.aside
            aria-modal="true"
            aria-label={props.title}
            className={classNames("confirmation-dialog", {"confirmation-dialog--danger": danger})}
            role="dialog"
            style={styles}
          >
            <button aria-label="Close dialog" className="confirmation-dialog__close-button" onClick={() => props.onDecline()} type="button">
              <CloseIcon className="dialog__close-icon" />
            </button>
            <div className="confirmation-dialog__icon-content-wrapper">
              {props.icon && <props.icon className="confirmation-dialog__icon" />}
              <div className="confirmation-dialog__content">
                <div>
                  <h2 className="confirmation-dialog__title">{props.title}</h2>
                  {props.warning && (
                    <div className="confirmation-dialog__warning">
                      <WarningIcon />
                      <p>{t("ConfirmationDialog.warning")}</p>
                    </div>
                  )}
                  {props.text && (
                    <div className="confirmation-dialog__text">
                      <p>{props.text}</p>
                    </div>
                  )}
                  {props.items && (
                    <ul className="confirmation-dialog__items">
                      {props.items.split("\n").map((item, index) => (
                        <li key={`${item}-${index}`}>{item}</li>
                      ))}
                    </ul>
                  )}
                  {props.textAfterItems && (
                    <div className="confirmation-dialog__text">
                      <p>{props.textAfterItems}</p>
                    </div>
                  )}
                  {props.checkbox && (
                    <label className="confirmation-dialog__checkbox-wrapper">
                      <input
                        type="checkbox"
                        className="confirmation-dialog__checkbox"
                        checked={props.checkbox.checked}
                        onChange={(e) => props.checkbox?.onChange?.(e.target.checked)}
                      />
                      <span className="confirmation-dialog__checkbox-label">{props.checkbox.label}</span>
                    </label>
                  )}
                </div>
                {props.checkbox && (
                  <div className="confirmation-dialog__error-message">
                    {props.checkbox.showError && (
                      <>
                        <WarningIcon />
                        <p>{t("ConfirmationDialog.deleteAccountWarning")}</p>
                      </>
                    )}
                  </div>
                )}
                <div className="confirmation-dialog__buttons">
                  <button
                    aria-label={props.onDeclineLabel ?? t("ConfirmationDialog.no")}
                    className={otherButtonClassName}
                    onClick={() => props.onDecline()}
                    type="button"
                    ref={props.initialFocus === "decline" ? focusOnMount : undefined}
                  >
                    {props.onDeclineLabel ?? t("ConfirmationDialog.no")}
                  </button>
                  <button
                    aria-label={props.onAcceptLabel ?? t("ConfirmationDialog.yes")}
                    className={classNames("confirmation-dialog__button", "confirmation-dialog__button--accept", {
                      "confirmation-dialog__button--danger": props.variant === "danger",
                    })}
                    onClick={() => props.onAccept()}
                    type="button"
                  >
                    {props.onAcceptLabel ?? t("ConfirmationDialog.yes")}
                  </button>
                  {props.onExtraOption && props.onExtraOptionLabel && (
                    <button aria-label={props.onExtraOptionLabel} className={otherButtonClassName} onClick={() => props.onExtraOption!()} type="button">
                      {props.onExtraOptionLabel}
                    </button>
                  )}
                </div>
              </div>
            </div>
          </animated.aside>
        )}
      </Transition>
    </Portal>
  );
};
