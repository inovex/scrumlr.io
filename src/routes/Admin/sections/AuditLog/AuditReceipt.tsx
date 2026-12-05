import {useEffect, useState} from "react";
import {useTranslation} from "react-i18next";
import classNames from "classnames";
import {AuditBoardDeletionReceipt, AuditUserDeletionReceipt} from "types/adminAudit";
import {getColorClassName} from "constants/colors";
import {AdminCard} from "../../components/AdminCard";
import {useAdminAnnounce} from "../../components/AdminLiveRegion";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import {useAccountTypeLabel} from "../Administrators/adminUsers";
import {shortUserId, useUsersDataTexts} from "../UsersData/usersDataModel";
import {AuditField} from "./AuditField";
import {formatLocal, formatUtc, useAuditTexts} from "./auditLogModel";
import "./AuditLog.scss";

type AuditReceiptProps = {
  receipt: AuditUserDeletionReceipt | AuditBoardDeletionReceipt;
  // title of the card; by default "Receipt"
  title?: string;
  // shows the id of a deleted user shortened, e.g. in the receipt that is handed to the person right after the deletion
  shortUserIds?: boolean;
  // announces the result of copying in the live region of the page instead of next to the button
  announceCopy?: boolean;
  // focuses the title when shown, e.g. when the receipt replaces the form of a deletion
  focusTitleOnMount?: boolean;
};

// result of the last copy; counted, so a repeated result is announced again
type CopyResult = {state: "idle" | "copied" | "failed"; count: number};

type Line = {id: string; label: string; value: string};

const ID = "admin-audit-receipt";

const isUserReceipt = (receipt: AuditReceiptProps["receipt"]): receipt is AuditUserDeletionReceipt => "userId" in receipt;

/**
 * Receipt of a deleted user or board, as it was handed out when deleting: what was deleted, why and by whom.
 * It can be copied as text, e.g. for the person who asked for the deletion or the ticket.
 */
export const AuditReceipt = ({receipt, title, shortUserIds = false, announceCopy = false, focusTitleOnMount = false}: AuditReceiptProps) => {
  const {t, i18n} = useTranslation();
  const announce = useAdminAnnounce();
  const {backupNoticeText} = useUsersDataTexts();

  useEffect(() => {
    if (focusTitleOnMount) {
      document.getElementById(`${ID}-title`)?.focus();
    }
  }, [focusTitleOnMount]);
  const {reasonLabel} = useAuditTexts();
  const accountTypeLabel = useAccountTypeLabel();
  const [copyResult, setCopyResult] = useState<CopyResult>({state: "idle", count: 0});

  const fields: Line[] = [{id: "entry", label: t("Admin.AuditLog.Receipt.entryId"), value: receipt.auditId}];
  if (isUserReceipt(receipt)) {
    const accountType = accountTypeLabel(receipt.accountType);
    fields.push(
      {id: "user", label: t("Admin.AuditLog.Receipt.userId"), value: shortUserIds ? shortUserId(receipt.userId) : receipt.userId},
      {id: "accountType", label: t("Admin.AuditLog.Receipt.accountType"), value: receipt.providerName ? `${accountType} (${receipt.providerName})` : accountType}
    );
  } else {
    fields.push({id: "board", label: t("Admin.AuditLog.Receipt.boardId"), value: receipt.boardId});
  }
  fields.push(
    // local time of the reader and UTC, which is the same for the person who asked for the deletion
    {id: "deletedAt", label: t("Admin.AuditLog.Receipt.deletedAt"), value: `${formatLocal(receipt.deletedAt, i18n.language)} (${formatUtc(receipt.deletedAt)})`},
    {id: "deletedBy", label: t("Admin.AuditLog.Receipt.deletedBy"), value: receipt.actorLabel},
    {id: "reason", label: t("Admin.AuditLog.Receipt.reason"), value: reasonLabel(receipt.reasonCode)}
  );
  if (receipt.ticketRef) {
    fields.push({id: "reference", label: t("Admin.AuditLog.Receipt.reference"), value: receipt.ticketRef});
  }

  const scope: {id: string; text: string}[] = isUserReceipt(receipt)
    ? [
        {id: "notes", text: t("Admin.AuditLog.Receipt.notes", {count: receipt.counts.notes})},
        {id: "votes", text: t("Admin.AuditLog.Receipt.votes", {count: receipt.counts.votes})},
        {id: "reactions", text: t("Admin.AuditLog.Receipt.reactions", {count: receipt.counts.reactions})},
        {id: "templates", text: t("Admin.AuditLog.Receipt.templates", {count: receipt.counts.templates})},
        {id: "foreignVotes", text: t("Admin.AuditLog.Receipt.foreignVotes", {count: receipt.counts.foreignVotesOnNotes})},
        {id: "foreignReactions", text: t("Admin.AuditLog.Receipt.foreignReactions", {count: receipt.counts.foreignReactionsOnNotes})},
        {id: "boardsDeleted", text: t("Admin.AuditLog.Receipt.boardsDeleted", {count: receipt.boardsDeleted.length})},
        {id: "boardsTransferred", text: t("Admin.AuditLog.Receipt.boardsTransferred", {count: receipt.boardsTransferred.length})},
        {id: "boardsLeft", text: t("Admin.AuditLog.Receipt.boardsLeft", {count: receipt.boardsLeft})},
      ]
    : [
        {id: "notes", text: t("Admin.AuditLog.Receipt.notes", {count: receipt.counts.notes})},
        {id: "participants", text: t("Admin.AuditLog.Receipt.participants", {count: receipt.counts.participants})},
      ];

  // the same text as in the preview of the deletion, named by the server
  const backupNotice = backupNoticeText(receipt.backupNotice);

  const heading = title ?? t("Admin.AuditLog.Receipt.title");

  const asText = () =>
    [heading, ...fields.map(({label, value}) => `${label}: ${value}`), `${t("Admin.AuditLog.Receipt.scope")}:`, ...scope.map(({text}) => `- ${text}`), backupNotice].join("\n");

  const finish = (state: CopyResult["state"]) => {
    setCopyResult((previous) => ({state, count: previous.count + 1}));
    if (announceCopy) {
      announce(t(state === "copied" ? "Admin.AuditLog.Receipt.copied" : "Admin.AuditLog.Receipt.copyFailed"));
    }
  };

  const copy = () => {
    // not available e.g. outside of secure contexts
    const clipboard = typeof navigator === "undefined" ? undefined : navigator.clipboard;
    if (!clipboard) {
      finish("failed");
      return;
    }
    clipboard.writeText(asText()).then(
      () => finish("copied"),
      () => finish("failed")
    );
  };

  return (
    <AdminCard className="admin-audit-receipt" title={heading} titleId={`${ID}-title`} focusableTitle={focusTitleOnMount} description={t("Admin.AuditLog.Receipt.description")}>
      <dl className="admin-audit-entry__fields">
        {fields.map(({id, label, value}) => (
          <AuditField key={id} label={label}>
            {value}
          </AuditField>
        ))}
        <AuditField label={t("Admin.AuditLog.Receipt.scope")}>
          <ul className="admin-audit-receipt__scope">
            {scope.map(({id, text}) => (
              <li key={id}>{text}</li>
            ))}
          </ul>
        </AuditField>
      </dl>
      <p className="admin-audit-entry__note">{backupNotice}</p>
      <div className="admin-audit-receipt__copy">
        <button type="button" className={classNames("button", "button--secondary", "button--small", getColorClassName(ADMIN_ACCENT_COLOR))} onClick={copy}>
          {t("Admin.AuditLog.Receipt.copy")}
        </button>
        {/* announced by the live region of the page or by this status */}
        <span
          role={announceCopy ? undefined : "status"}
          aria-hidden={announceCopy || undefined}
          className={classNames("admin-audit-receipt__copy-state", {"admin-audit-receipt__copy-state--failed": copyResult.state === "failed"})}
        >
          {/* a new element per result, and a different trailing (invisible) space for repeated results, so they are announced again */}
          {copyResult.state !== "idle" && (
            <span key={copyResult.count}>
              {t(copyResult.state === "copied" ? "Admin.AuditLog.Receipt.copied" : "Admin.AuditLog.Receipt.copyFailed")}
              {copyResult.count % 2 === 1 ? " " : ""}
            </span>
          )}
        </span>
      </div>
    </AdminCard>
  );
};
