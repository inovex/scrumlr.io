import {useState} from "react";
import {useTranslation} from "react-i18next";
import classNames from "classnames";
import {AuditBoardDeletionReceipt, AuditUserDeletionReceipt} from "types/adminAudit";
import {getColorClassName} from "constants/colors";
import {AdminCard} from "../../components/AdminCard";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import {useAccountTypeLabel} from "../Administrators/adminUsers";
import {AuditField} from "./AuditField";
import {formatUtc, useAuditTexts} from "./auditLogModel";

type AuditReceiptProps = {receipt: AuditUserDeletionReceipt | AuditBoardDeletionReceipt};

// result of the last copy; counted, so a repeated result is announced again
type CopyResult = {state: "idle" | "copied" | "failed"; count: number};

type Line = {id: string; label: string; value: string};

const ID = "admin-audit-receipt";

const isUserReceipt = (receipt: AuditReceiptProps["receipt"]): receipt is AuditUserDeletionReceipt => "userId" in receipt;

/**
 * Receipt of a deleted user or board, as it was handed out when deleting: what was deleted, why and by whom.
 * It can be copied as text, e.g. for the person who asked for the deletion or the ticket.
 */
export const AuditReceipt = ({receipt}: AuditReceiptProps) => {
  const {t} = useTranslation();
  const {reasonLabel} = useAuditTexts();
  const accountTypeLabel = useAccountTypeLabel();
  const [copyResult, setCopyResult] = useState<CopyResult>({state: "idle", count: 0});

  const fields: Line[] = [{id: "entry", label: t("Admin.AuditLog.Receipt.entryId"), value: receipt.auditId}];
  if (isUserReceipt(receipt)) {
    const accountType = accountTypeLabel(receipt.accountType);
    fields.push(
      {id: "user", label: t("Admin.AuditLog.Receipt.userId"), value: receipt.userId},
      {id: "accountType", label: t("Admin.AuditLog.Receipt.accountType"), value: receipt.providerName ? `${accountType} (${receipt.providerName})` : accountType}
    );
  } else {
    fields.push({id: "board", label: t("Admin.AuditLog.Receipt.boardId"), value: receipt.boardId});
  }
  fields.push(
    {id: "deletedAt", label: t("Admin.AuditLog.Receipt.deletedAt"), value: formatUtc(receipt.deletedAt)},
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

  const backupNotice =
    receipt.backupNotice.key.endsWith(".withDays") && typeof receipt.backupNotice.days === "number"
      ? t("Admin.AuditLog.Receipt.backupWithDays", {count: receipt.backupNotice.days})
      : t("Admin.AuditLog.Receipt.backupGeneral");

  const asText = () =>
    [
      t("Admin.AuditLog.Receipt.title"),
      ...fields.map(({label, value}) => `${label}: ${value}`),
      `${t("Admin.AuditLog.Receipt.scope")}:`,
      ...scope.map(({text}) => `- ${text}`),
      backupNotice,
    ].join("\n");

  const finish = (state: CopyResult["state"]) => setCopyResult((previous) => ({state, count: previous.count + 1}));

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
    <AdminCard className="admin-audit-receipt" title={t("Admin.AuditLog.Receipt.title")} titleId={`${ID}-title`} description={t("Admin.AuditLog.Receipt.description")}>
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
        <span role="status" className={classNames("admin-audit-receipt__copy-state", {"admin-audit-receipt__copy-state--failed": copyResult.state === "failed"})}>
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
