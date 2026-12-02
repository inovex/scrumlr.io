import {FC, useRef, useState} from "react";
import {ParticipantWithUser} from "store/features/participants/types";
import {useImageChecker} from "utils/hooks/useImageChecker";
import {addProtocol} from "utils/images";
import {useAppDispatch, useAppSelector} from "store";
import {editNote, onNoteBlur, onNoteFocus} from "store/features";
import {useTranslation} from "react-i18next";
import {isEqual} from "underscore";
import classNames from "classnames";
import {createPortal} from "react-dom";
import {Toast} from "utils/Toast";
import {useEmojiAutocomplete} from "utils/hooks/useEmojiAutocomplete";
import {EmojiSuggestions} from "components/EmojiSuggestions";
import TextareaAutosize from "react-textarea-autosize";
import {CharacterCountIndicator, isCharacterCountVisible} from "components/CharacterCountIndicator/CharacterCountIndicator";
import {MAX_NOTE_LENGTH} from "constants/misc";
import i18n from "../../../i18n";
import "./NoteDialogNoteContent.scss";

type NoteDialogNoteContentProps = {
  noteId?: string;
  authorId: string;
  text: string;
  viewer: ParticipantWithUser;
  isStackedNote: boolean;
};

export const NoteDialogNoteContent: FC<NoteDialogNoteContentProps> = ({noteId, authorId, text, viewer, isStackedNote}: NoteDialogNoteContentProps) => {
  const ref = useRef<HTMLTextAreaElement>(null);
  const [imageZoom, setImageZoom] = useState(false);
  const dispatch = useAppDispatch();
  const {t} = useTranslation();
  const editable = viewer.user.id === authorId || viewer.role === "OWNER" || viewer.role === "MODERATOR";
  const boardLocked = useAppSelector((state) => state.board.data!.isLocked);
  const isModerator = viewer.role === "OWNER" || viewer.role === "MODERATOR";

  const note = useAppSelector((state) => state.notes.find((n) => n.id === noteId));
  const [noteValue, setNoteValue] = useState(text);

  const author = useAppSelector((state) => {
    const noteAuthor = state.participants?.others?.find((p) => p.user.id === authorId) ?? state.participants?.self;
    const isSelf = noteAuthor?.user.id === state.participants?.self!.user.id;
    const displayName = isSelf ? t("Note.me") : noteAuthor!.user.name;
    return {
      ...noteAuthor,
      displayName,
      isSelf,
    };
  }, isEqual);

  const onFocus = () => {
    dispatch(onNoteFocus());
  };

  const onEdit = () => {
    if (editable && noteValue !== text && noteValue.length > 0) {
      dispatch(
        editNote({
          noteId: noteId!,
          request: {
            text: noteValue,
          },
        })
      );
    } else if (editable && noteValue.length === 0) {
      Toast.info({
        title: i18n.t("Toast.emptyNoteDialog"),
      });
    }
    dispatch(onNoteBlur());
  };

  const isImage = useImageChecker(noteValue);

  const showFooter = note?.edited || isCharacterCountVisible(noteValue.length, MAX_NOTE_LENGTH);

  const {...emoji} = useEmojiAutocomplete<HTMLTextAreaElement, HTMLDivElement>({
    inputRef: ref,
    value: noteValue,
    onValueChange: setNoteValue,
    suggestionsHidden: isStackedNote,
  });

  return (
    <div className="note-dialog__note-content" ref={emoji.containerRef}>
      {isImage ? (
        <>
          <button className={"note-dialog__note-content-image-container"} onClick={() => setImageZoom(!imageZoom)}>
            <img
              src={addProtocol(noteValue)}
              className={classNames("note-dialog__note-content--image")}
              alt={t("Note.userImageAlt", {user: author.isSelf ? t("Note.you") : author.displayName})}
              draggable={false} // safari bugfix
            />
          </button>
          {imageZoom &&
            createPortal(
              <>
                <button className={"note-dialog__note-content-image-container"} onClick={() => setImageZoom(false)}>
                  <img
                    src={addProtocol(noteValue)}
                    className="note-dialog__note-content--image-zoom"
                    alt={t("Note.userImageAlt", {user: author.isSelf ? t("Note.you") : author.displayName})}
                  />
                </button>
                <button className="note-dialog__note-content--image-zoom-backdrop" onClick={() => setImageZoom(false)} tabIndex={-1} />
              </>,
              document.getElementsByClassName("stack-view")[0]!
            )}
        </>
      ) : (
        <>
          <TextareaAutosize
            aria-label="Edit note"
            ref={ref}
            data-clarity-mask="True"
            className={classNames("note-dialog__note-content-text", {"note-dialog__note-content-text--with-footer": showFooter})}
            disabled={!editable || (!isModerator && boardLocked)}
            onBlur={onEdit}
            onFocus={onFocus}
            {...emoji.inputBindings}
            onKeyDown={(e) => {
              emoji.inputBindings.onKeyDown(e);
              if (e.defaultPrevented) return;

              if (e.key === "Enter" && !e.shiftKey) {
                e.preventDefault();
                e.currentTarget.blur();
              }

              if (e.key === "Escape") {
                e.currentTarget.blur();
                e.stopPropagation();
              }
            }}
          />

          {showFooter && (
            <div className="note-dialog__note-content-footer">
              {note?.edited && <div className="note-dialog__marker-edited">({t("Note.edited")})</div>}
              <CharacterCountIndicator value={noteValue} maxLength={MAX_NOTE_LENGTH} />
            </div>
          )}
          {!isStackedNote && <EmojiSuggestions {...emoji.suggestionsProps} />}
        </>
      )}
    </div>
  );
};
