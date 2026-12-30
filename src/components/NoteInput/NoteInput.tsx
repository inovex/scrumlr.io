import {useRef, useState} from "react";
import {AddImageIcon, LockClosedIcon, PlusIcon, StarIcon} from "components/Icon";
import {useTranslation} from "react-i18next";
import {useHotkeys} from "react-hotkeys-hook";
import {Toast} from "utils/Toast";
import {useImageChecker} from "utils/hooks/useImageChecker";
import TextareaAutosize from "react-textarea-autosize";
import {hotkeyMap} from "constants/hotkeys";
import {useEmojiAutocomplete} from "utils/hooks/useEmojiAutocomplete";
import {EmojiSuggestions} from "components/EmojiSuggestions";
import {CharacterCountIndicator} from "components/CharacterCountIndicator/CharacterCountIndicator";
import {MAX_NOTE_LENGTH} from "constants/misc";
import {useAppDispatch, useAppSelector} from "store";
import {addNote, Column, editColumn} from "store/features";
import {isParticipantModerator} from "utils/participant";
import {GifPicker} from "./GifPicker";
import "./NoteInput.scss";

export interface NoteInputProps {
  column: Column;
}

export const NoteInput = ({column}: NoteInputProps) => {
  const dispatch = useAppDispatch();
  const {t} = useTranslation();

  const [noteValue, setNoteValue] = useState("");

  const [toastDisplayed, setToastDisplayed] = useState(false);
  const boardLocked = useAppSelector((state) => state.board.data!.isLocked);
  const isModerator = useAppSelector((state) => isParticipantModerator(state.participants!.self!.role));

  const toggleColumnVisibility = () => {
    dispatch(
      editColumn({
        id: column.id,
        column: {
          ...column,
          visible: !column.visible,
        },
      })
    );
  };

  const dispatchAddNote = (content: string) => {
    if (!content.trim()) return;
    dispatch(addNote({columnId: column.id, text: content}));
    if (!column.visible && !toastDisplayed) {
      Toast.info({
        title: t("Toast.noteToHiddenColumn"),
        buttons: [t("Toast.noteToHiddenColumnButton")],
        firstButtonOnClick: toggleColumnVisibility,
      });
      setToastDisplayed(true);
    }
  };

  const noteInputRef = useRef<HTMLTextAreaElement | null>(null);
  const {value, ...emoji} = useEmojiAutocomplete<HTMLTextAreaElement, HTMLFormElement>({
    inputRef: noteInputRef,
    value: noteValue,
    onValueChange: setNoteValue,
  });

  const {SELECT_NOTE_INPUT_FIRST_KEY} = hotkeyMap;
  const hotkeyCombos = SELECT_NOTE_INPUT_FIRST_KEY.map((firstKey) => `${firstKey}+${column.index + 1}`).join(",");
  useHotkeys(
    hotkeyCombos,
    (e: KeyboardEvent) => {
      e.preventDefault();
      noteInputRef.current?.scrollIntoView({behavior: "smooth"});
      noteInputRef.current?.select();
    },
    {enabled: column.index + 1 <= 9},
    [noteInputRef]
  );

  const isImage = useImageChecker(value);

  return (
    <form
      className="note-input"
      onSubmit={(e) => {
        e.preventDefault();
        dispatchAddNote(value);
        setNoteValue("");
      }}
      ref={emoji.containerRef}
    >
      {!isModerator && boardLocked && <LockClosedIcon className="note-input__lock-icon" />}
      <TextareaAutosize
        data-clarity-mask="True"
        disabled={!isModerator && boardLocked}
        ref={noteInputRef}
        className="note-input__input"
        placeholder={t("NoteInput.placeholder")}
        {...emoji.inputBindings}
        onKeyDown={(e) => {
          // handle emoji input
          emoji.inputBindings.onKeyDown(e);
          if (e.defaultPrevented) return;

          // other functions
          if (e.key === "Enter" && !e.shiftKey) {
            e.preventDefault();
            e.currentTarget.form?.requestSubmit();
          }

          if (e.key === "Escape") {
            e.currentTarget.blur();
          }
        }}
      />
      <EmojiSuggestions {...emoji.suggestionsProps} />
      {isImage && (
        <div className="note-input__image-indicator" title={t("NoteInput.imageInfo")}>
          <AddImageIcon className="note-input__icon--image" />
          <StarIcon className="note-input__icon--star star-1" />
          <StarIcon className="note-input__icon--star star-2" />
          <StarIcon className="note-input__icon--star star-3" />
        </div>
      )}
      <GifPicker
        disabled={!isModerator && boardLocked}
        onSelect={(url) => {
          setNoteValue(url);
          noteInputRef.current?.focus();
        }}
      />
      <button
        disabled={!isModerator && boardLocked}
        type="submit"
        tabIndex={-1} // skip focus
        className="note-input__add-button"
        aria-label={t("NoteInput.create")}
        title={t("NoteInput.create")}
      >
        <PlusIcon className="note-input__icon--add" />
      </button>
      <CharacterCountIndicator value={value} maxLength={MAX_NOTE_LENGTH} />
    </form>
  );
};
