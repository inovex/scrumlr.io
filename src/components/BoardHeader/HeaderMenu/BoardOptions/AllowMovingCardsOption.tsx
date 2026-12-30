import {useAppDispatch, useAppSelector} from "store";
import {editBoard} from "store/features";
import {useTranslation} from "react-i18next";
import {BoardOption} from "./BoardOption";
import {BoardOptionButton} from "./BoardOptionButton";
import {BoardOptionToggle} from "./BoardOptionToggle";
import "../BoardSettings/BoardSettings.scss";

export const AllowMovingCardsOption = () => {
  const dispatch = useAppDispatch();
  const {t} = useTranslation();
  const allowMovingCards = useAppSelector((state) => state.board.data?.allowStacking);

  return (
    <BoardOption data-testid="moving">
      <BoardOptionButton
        label={t("BoardSettings.AllowNoteRepositioningOption")}
        onClick={() => dispatch(editBoard({allowStacking: !allowMovingCards}))}
        role="switch"
        aria-checked={!!allowMovingCards}
      >
        <BoardOptionToggle active={!!allowMovingCards} />
      </BoardOptionButton>
    </BoardOption>
  );
};
