import {useState} from "react";
import {useTranslation} from "react-i18next";
import classNames from "classnames";
import {AuditBoardDeletionReceipt, AuditUserDeletionReceipt} from "types/adminAudit";
import {getColorClassName} from "constants/colors";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import {useAccountTypeLabel} from "../Administrators/adminUsers";
import {AuditField} from "./AuditField";
import {formatUtc, useAuditTexts} from "./auditLogModel";

type AuditReceiptProps = {receipt: AuditUserDeletionReceipt | AuditBoardDeletionReceipt};

type CopyState = "idle" | "copied" | "failed";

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
  const [copyState, setCopyState] = useState<CopyState>("idle");

  const fields: {label: string; value: string}[] = [{label: t("Admin.AuditLog.Receipt.entryId"), value: receipt.auditId}];
  if (isUserReceipt(receipt)) {
    fields.push({label: t("Admin.AuditLog.Receipt.userId"), value: receipt.userId});
    const accountType = accountTypeLabel(receipt.accountType);
    fields.push({label: t("Admin.AuditLog.Receipt.accountType"), value: receipt.providerName ? `${accountType} (${receipt.providerName})` : accountType});
  } else {
    fields.push({label: t("Admin.AuditLog.Receipt.boardId"), value: receipt.boardId});
  }
  fields.push(
    {label: t("Admin.AuditLog.Receipt.deletedAt"), value: formatUtc(receipt.deletedAt)},
    {label: t("Admin.AuditLog.Receipt.deletedBy"), value: receipt.actorLabel},
    {label: t("Admin.AuditLog.Receipt.reason"), value: reasonLabel(receipt.reasonCode)}
  );
  if (receipt.ticketRef) {
    fields.push({label: t("Admin.AuditLog.Receipt.reference"), value: receipt.ticketRef});
  }

  const scope = isUserReceipt(receipt)
    ? [
        t("Admin.AuditLog.Receipt.notes", {count: receipt.counts.notes}),
        t("Admin.AuditLog.Receipt.votes", {count: receipt.counts.votes}),
        t("Admin.AuditLog.Receipt.reactions", {count: receipt.counts.reactions}),
        t("Admin.AuditLog.Receipt.templates", {count: receipt.counts.templates}),
        t("Admin.AuditLog.Receipt.foreignVotes", {count: receipt.counts.foreignVotesOnNotes}),
        t("Admin.AuditLog.Receipt.foreignReactions", {count: receipt.counts.foreignReactionsOnNotes}),
        t("Admin.AuditLog.Receipt.boardsDeleted", {count: receipt.boardsDeleted.length}),
        t("Admin.AuditLog.Receipt.boardsTransferred", {count: receipt.boardsTransferred.length}),
        t("Admin.AuditLog.Receipt.boardsLeft", {count: receipt.boardsLeft}),
      ]
    : [t("Admin.AuditLog.Receipt.notes", {count: receipt.counts.notes}), t("Admin.AuditLog.Receipt.participants", {count: receipt.counts.participants})];

  const backupNotice =
    receipt.backupNotice.key.endsWith(".withDays") && typeof receipt.backupNotice.days === "number"
      ? t("Admin.AuditLog.Receipt.backupWithDays", {count: receipt.backupNotice.days})
      : t("Admin.AuditLog.Receipt.backupGeneral");

  const asText = () =>
    [
      t("Admin.AuditLog.Receipt.title"),
      ...fields.map(({label, value}) => `${label}: ${value}`),
      `${t("Admin.AuditLog.Receipt.scope")}:`,
      ...scope.map((line) => `- ${line}`),
      backupNotice,
    ].join("\n");

  const copy = () => {
    setCopyState("idle");
    const clipboard = typeof navigator !== "undefined" ? navigator.clipboard : undefined;
    if (!clipboard) {
      setCopyState("failed");
      return;
    }
    clipboard.writeText(asText()).then(
      () => setCopyState("copied"),
      () => setCopyState("failed")
    );
  };

  return (
    <section className="admin-card admin-audit-receipt" aria-labelledby={`${ID}-title`}>
      <div className="admin-card__head">
        <h2 id={`${ID}-title`} className="admin-card__title">
          {t("Admin.AuditLog.Receipt.title")}
        </h2>
        <p className="admin-card__description">{t("Admin.AuditLog.Receipt.description")}</p>
      </div>
      <dl className="admin-audit-entry__fields">
        {fields.map(({label, value}) => (
          <AuditField key={label} label={label}>
            {value}
          </AuditField>
        ))}
        <AuditField label={t("Admin.AuditLog.Receipt.scope")}>
          <ul className="admin-audit-receipt__scope">
            {scope.map((line) => (
              <li key={line}>{line}</li>
            ))}
          </ul>
        </AuditField>
      </dl>
      <p className="admin-audit-entry__note">{backupNotice}</p>
      <div className="admin-audit-receipt__copy">
        <button type="button" className={classNames("button", "button--secondary", "button--small", getColorClassName(ADMIN_ACCENT_COLOR))} onClick={copy}>
          {t("Admin.AuditLog.Receipt.copy")}
        </button>
        <span role="status" className={classNames("admin-audit-receipt__copy-state", {"admin-audit-receipt__copy-state--failed": copyState === "failed"})}>
          {copyState === "copied" && t("Admin.AuditLog.Receipt.copied")}
          {copyState === "failed" && t("Admin.AuditLog.Receipt.copyFailed")}
        </span>
      </div>
    </section>
  );
};
