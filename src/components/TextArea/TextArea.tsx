import TextareaAutosize from "react-textarea-autosize";
import classNames from "classnames";
import {Dispatch, FocusEvent, forwardRef, MouseEvent, SetStateAction, useImperativeHandle, useRef} from "react";
import {useEmojiAutocomplete} from "utils/hooks/useEmojiAutocomplete";
import {useSubmitOnShortcut} from "utils/hooks/useSubmitOnShortcut";
import {EmojiSuggestions} from "components/EmojiSuggestions";
import "./TextArea.scss";

export type TextAreaProps = {
  className?: string;
  input: string;
  setInput: Dispatch<SetStateAction<string>>;

  rows?: number;
  extendable?: boolean;
  // embedded:      to be used inside another component
  // not embedded:  form component like input
  embedded?: boolean;
  fitted?: boolean; // affects the text, padding, and border-radius rn
  border?: "none" | "normal" | "thick" | "transparent";
  textAlign?: "left" | "center";
  textDim?: boolean; // affects default text and its hover/focus color

  placeholder?: string;
  emojiSuggestions?: boolean;

  maxLength?: number;
  disabled?: boolean;
  readOnly?: boolean;
  ariaLabel?: string;

  autoFocus?: boolean;
  onFocus?: (e: FocusEvent<HTMLTextAreaElement>) => void;
  onBlur?: (e: FocusEvent<HTMLTextAreaElement>) => void;
  onClick?: (e: MouseEvent<HTMLTextAreaElement>) => void;
  onDoubleClick?: (e: MouseEvent<HTMLTextAreaElement>) => void;
  onSubmit?: () => void; // caused by shortcut
  onCancel?: () => void; // caused by shortcut
};

const ROWS_DEFAULT = 7;

export const TextArea = forwardRef<HTMLTextAreaElement, TextAreaProps>((props, forwardedRef) => {
  const internalRef = useRef<HTMLTextAreaElement>(null);
  useImperativeHandle(forwardedRef, () => internalRef.current!); // use forwarded ref as internal

  useSubmitOnShortcut(internalRef, props.onSubmit);

  const rows = props.rows ?? ROWS_DEFAULT;

  const {value: _value, ...emoji} = useEmojiAutocomplete<HTMLTextAreaElement, HTMLDivElement>({
    inputRef: internalRef,
    value: props.input ?? "",
    onValueChange: props.setInput,
    maxInputLength: props.maxLength,
    suggestionsHidden: !props.emojiSuggestions,
  });

  return (
    <>
      <style>{`.text-area { --text-area-rows: ${rows} }`}</style>
      <TextareaAutosize
        {...emoji.inputBindings}
        ref={internalRef}
        className={classNames(
          props.className,
          "text-area",
          {
            "text-area--extendable": props.extendable,
            "text-area--embedded": props.embedded,
            "text-area--fitted": props.fitted,
            "text-area--text-dim": props.textDim,
          },
          `text-area--border-${props.border ?? "normal"}`,
          `text-area--text-align-${props.textAlign ?? "left"}`
        )}
        maxLength={props.maxLength}
        maxRows={props.extendable ? Number.MAX_SAFE_INTEGER : rows}
        placeholder={props.placeholder}
        aria-label={props.ariaLabel ?? props.placeholder}
        autoFocus={props.autoFocus}
        onFocus={props.onFocus}
        onBlur={props.onBlur}
        onClick={props.onClick}
        onDoubleClick={props.onDoubleClick}
        onKeyUp={(e) => {
          // handle emoji input first
          emoji.inputBindings.onKeyDown?.(e);
          if (e.defaultPrevented) return;

          // handle Enter key submission
          if (e.key === "Enter" && !e.shiftKey && props.onSubmit) {
            e.preventDefault();
            props.onSubmit();
          }
          // escape to cancel
          else if (e.key === "Escape") {
            e.preventDefault();
            props.onCancel?.();
          }
        }}
        disabled={props.disabled}
        readOnly={props.readOnly}
      />
      {props.emojiSuggestions ? <EmojiSuggestions {...emoji.suggestionsProps} /> : null}
    </>
  );
});
