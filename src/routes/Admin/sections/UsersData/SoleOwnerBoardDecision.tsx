import {useTranslation} from "react-i18next";
import classNames from "classnames";
import {SoleOwnerBoard} from "types/adminUsers";
import {AdminStatusBadge} from "../../components/AdminStatusBadge";
import {UNESCAPED, useUsersDataTexts} from "./usersDataModel";

/** What happens to a board the person owns alone; no action is chosen until the administrator decides. */
export type Decision = {action?: "DELETE_BOARD" | "TRANSFER"; newOwner?: string};

type SoleOwnerBoardDecisionProps = {
  board: SoleOwnerBoard;
  decision: Decision;
  onChange: (decision: Decision) => void;
  // the board was added to the plan after the preview was opened
  isNew: boolean;
};

/**
 * Choice for one board without another owner: delete it or transfer it to another member. The first candidate
 * is suggested in the selection only; the radio buttons have no default. Without other members it can only be deleted.
 */
export const SoleOwnerBoardDecision = ({board, decision, onChange, isNew}: SoleOwnerBoardDecisionProps) => {
  const {t} = useTranslation();
  const {roleLabel} = useUsersDataTexts();
  const id = `admin-delete-user-board-${board.id}`;
  const name = board.name ?? t("Admin.UsersData.Detail.unnamedBoard");
  const newOwner = decision.newOwner ?? board.candidates[0]?.id;

  return (
    <li className={classNames("admin-users__row", "admin-users__decision", {"admin-users__decision--new": isNew})}>
      <div role="radiogroup" aria-labelledby={`${id}-name`} className="admin-users__decision-group">
        <div className="admin-users__decision-head">
          <span id={`${id}-name`} className={classNames("admin-users__name", {"admin-users__name--unnamed": !board.name})}>
            {name}
          </span>{" "}
          <span className="admin-users__meta">{t("Admin.UsersData.Count.participants", {count: board.participantCount})}</span>{" "}
          {isNew && <AdminStatusBadge variant="warning">{t("Admin.UsersData.Delete.newBoard")}</AdminStatusBadge>}
        </div>
        <div className="admin-users__decision-options">
          <label className="admin-users__radio">
            <input type="radio" name={id} value="DELETE_BOARD" checked={decision.action === "DELETE_BOARD"} onChange={() => onChange({action: "DELETE_BOARD", newOwner})} />
            {t("Admin.UsersData.Delete.deleteBoard")}
          </label>{" "}
          {board.candidates.length > 0 ? (
            <div className="admin-users__transfer">
              <label className="admin-users__radio">
                <input type="radio" name={id} value="TRANSFER" checked={decision.action === "TRANSFER"} onChange={() => onChange({action: "TRANSFER", newOwner})} />
                {t("Admin.UsersData.Delete.transfer")}
              </label>
              <select
                className="admin-users__select"
                aria-label={t("Admin.UsersData.Delete.newOwnerOf", {board: name, ...UNESCAPED})}
                value={newOwner}
                // choosing a person is a decision for the transfer
                onChange={(event) => onChange({action: "TRANSFER", newOwner: event.target.value})}
              >
                {board.candidates.map((candidate) => (
                  <option key={candidate.id} value={candidate.id}>
                    {t("Admin.UsersData.Delete.candidate", {name: candidate.name, role: roleLabel(candidate.role), ...UNESCAPED})}
                  </option>
                ))}
              </select>
            </div>
          ) : (
            <p className="admin-users__hint">{t("Admin.UsersData.Delete.noOtherMember")}</p>
          )}
        </div>
      </div>
    </li>
  );
};
