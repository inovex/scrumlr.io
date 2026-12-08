import {FormEvent, useCallback, useEffect, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import {Link, useLocation, useParams} from "react-router";
import classNames from "classnames";
import {AdminUsersAPI} from "api/adminUsers";
import {ApiError} from "api/apiError";
import {AdminUserDetail, BoardDecision, DeletionPlan, DeletionReceipt, UserDeletionReasonCode} from "types/adminUsers";
import {getColorClassName} from "constants/colors";
import {ArrowLeftIcon, InfoIcon, WarningIcon} from "components/Icon";
import {AdminPageHeader} from "../../components/AdminPageHeader";
import {AdminCard} from "../../components/AdminCard";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {useAdminAnnounce} from "../../components/AdminLiveRegion";
import {AuditReceipt} from "../AuditLog/AuditReceipt";
import {formatLocal} from "../AuditLog/auditLogModel";
import {Decision, SoleOwnerBoardDecision} from "./SoleOwnerBoardDecision";
import {TicketRefField} from "./TicketRefField";
import {CountList} from "./CountList";
import {
  ADMINISTRATORS_PATH,
  UNESCAPED,
  USERS_DATA_PATH,
  UsersDataLocationState,
  errorCodeOf,
  isTicketRefTooLong,
  normalizeTicketRef,
  sharedNameOf,
  userDetailPath,
  userIdEnd,
  useUsersDataTexts,
} from "./usersDataModel";

const REASONS: UserDeletionReasonCode[] = ["DATA_SUBJECT_REQUEST", "ABUSE", "OTHER"];

const NOT_FOUND_CODES = ["USER_NOT_FOUND", "INVALID_ID"];

const ID = "admin-delete-user";

type PageState =
  | {status: "loading"}
  | {status: "form"}
  // the deletion isn't possible here; the reason is explained instead of the form
  | {status: "blocked"; reason: "selfDeletion" | "isAdmin" | "notFound"}
  | {status: "error"}
  | {status: "done"; receipt: DeletionReceipt; alreadyDeleted: boolean};

type FormErrors = {ticketRef?: string; form?: string};

const normalizeConfirmation = (value: string) => value.trim().replace(/\s+/g, " ");

const receiptOf = (error: unknown): DeletionReceipt | undefined => (error instanceof ApiError && error.status === 410 ? error.receipt : undefined);

// decisions for the boards of the current plan: boards that were in the shown plan keep theirs, others start without one
const mergeDecisions = (previous: Record<string, Decision>, plan: DeletionPlan): Record<string, Decision> =>
  Object.fromEntries(
    plan.soleOwnerBoards.map((board) => {
      const decision = previous[board.id];
      if (!decision) return [board.id, {}];
      const ownerStillPossible = board.candidates.some((candidate) => candidate.id === decision.newOwner);
      if (decision.action === "TRANSFER" && !ownerStillPossible) {
        // the chosen person can't take over anymore: decide again
        return [board.id, {}];
      }
      return [board.id, ownerStillPossible ? decision : {action: decision.action}];
    })
  );

/**
 * Page to delete a person: what will be deleted (numbers only), a decision for every board the person owns alone,
 * reason, optional ticket reference and the name typed to confirm. People whose name may be shared also type the end
 * of their id. Deleting replaces the form by the receipt; a plan that changed in the meantime keeps the decisions that
 * still apply, and a person deleted in the meantime shows the receipt of that deletion.
 */
export const DeleteUser = () => {
  const {t, i18n} = useTranslation();
  const {id = ""} = useParams();
  const location = useLocation();
  const announce = useAdminAnnounce();
  const {backupNoticeText} = useUsersDataTexts();

  const sharedName = sharedNameOf(location.state);
  const backState: UsersDataLocationState = {sharedName};

  const [state, setState] = useState<PageState>({status: "loading"});
  const [user, setUser] = useState<AdminUserDetail>();
  const [plan, setPlan] = useState<DeletionPlan>();
  const [decisions, setDecisions] = useState<Record<string, Decision>>({});
  const [newBoards, setNewBoards] = useState<string[]>([]);
  // counts the changed plans, so the warning is focused again when the plan changes once more
  const [outdated, setOutdated] = useState(0);
  const [reason, setReason] = useState<"" | UserDeletionReasonCode>("");
  const [ticketRef, setTicketRef] = useState("");
  const [confirmation, setConfirmation] = useState("");
  const [errors, setErrors] = useState<FormErrors>({});
  const [deleting, setDeleting] = useState(false);
  // guards against a second deletion before the state is updated, e.g. on a double click
  const deletingRef = useRef(false);
  const loadRequest = useRef(0);
  const warningRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (outdated > 0) {
      warningRef.current?.focus();
    }
  }, [outdated]);

  const load = useCallback(() => {
    loadRequest.current += 1;
    const request = loadRequest.current;
    setState({status: "loading"});
    void Promise.allSettled([AdminUsersAPI.getUser(id), AdminUsersAPI.getDeletionPreview(id)]).then(([userResult, planResult]) => {
      if (request !== loadRequest.current) return;
      if (userResult.status === "fulfilled") {
        setUser(userResult.value);
      }
      if (planResult.status === "fulfilled") {
        // an answer without plan is treated like a failed request
        if (userResult.status === "fulfilled" && planResult.value) {
          setPlan(planResult.value);
          setDecisions(mergeDecisions({}, planResult.value));
          setNewBoards([]);
          setOutdated(0);
          setState({status: "form"});
          return;
        }
      } else {
        const previousReceipt = receiptOf(planResult.reason);
        if (previousReceipt) {
          setState({status: "done", receipt: previousReceipt, alreadyDeleted: true});
          return;
        }
        const code = errorCodeOf(planResult.reason);
        if (code === "SELF_DELETION" || code === "USER_IS_ADMIN") {
          setState({status: "blocked", reason: code === "SELF_DELETION" ? "selfDeletion" : "isAdmin"});
          return;
        }
      }
      const notFound = [userResult, planResult].some((result) => result.status === "rejected" && NOT_FOUND_CODES.includes(errorCodeOf(result.reason) ?? ""));
      setState(notFound ? {status: "blocked", reason: "notFound"} : {status: "error"});
    });
  }, [id]);

  useEffect(() => {
    load();
  }, [load]);

  const name = user?.name ?? "";
  // without knowing that the name is unique, the end of the id is typed as well
  const expectedConfirmation = sharedName === false ? name : `${name} ${userIdEnd(id)}`;
  const boardsDecided =
    !!plan &&
    plan.soleOwnerBoards.every((board) => {
      const decision = decisions[board.id];
      return decision?.action === "DELETE_BOARD" || (decision?.action === "TRANSFER" && !!(decision.newOwner ?? board.candidates[0]?.id));
    });
  const confirmed = !!name && normalizeConfirmation(confirmation) === normalizeConfirmation(expectedConfirmation);
  const ready = boardsDecided && reason !== "" && confirmed;

  const finish = (receipt: DeletionReceipt, alreadyDeleted: boolean) => {
    setState({status: "done", receipt, alreadyDeleted});
  };

  const alreadyDeletedText = useCallback(
    (receipt: DeletionReceipt) => t("Admin.UsersData.Delete.alreadyDeleted", {date: formatLocal(receipt.deletedAt, i18n.language), actor: receipt.actorLabel, ...UNESCAPED}),
    [t, i18n.language]
  );

  // the result is announced, and the heading of the receipt is focused by the receipt
  useEffect(() => {
    if (state.status !== "done") return;
    announce(state.alreadyDeleted ? alreadyDeletedText(state.receipt) : t("Admin.UsersData.Delete.deleted"));
  }, [state, announce, alreadyDeletedText, t]);

  // errors are shown as alerts next to the form or the field
  const fail = (message: string, field?: keyof FormErrors) => setErrors({[field ?? "form"]: message});

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (!plan || !ready || deletingRef.current) return;
    if (isTicketRefTooLong(ticketRef)) {
      fail(t("Admin.UsersData.ticketRefTooLong"), "ticketRef");
      return;
    }
    const boards: BoardDecision[] = plan.soleOwnerBoards.map((board) => {
      const decision = decisions[board.id];
      return decision.action === "TRANSFER" ? {id: board.id, action: "TRANSFER", newOwner: (decision.newOwner ?? board.candidates[0].id)!} : {id: board.id, action: "DELETE_BOARD"};
    });
    deletingRef.current = true;
    setDeleting(true);
    setErrors({});
    AdminUsersAPI.deleteUser(id, {planVersion: plan.planVersion, boards, reasonCode: reason as UserDeletionReasonCode, ticketRef: normalizeTicketRef(ticketRef)})
      .then((receipt) => finish(receipt, false))
      .catch((error: unknown) => {
        const previousReceipt = receiptOf(error);
        if (previousReceipt) {
          finish(previousReceipt, true);
          return;
        }
        const code = errorCodeOf(error);
        if (code === "DELETION_PLAN_OUTDATED" && error instanceof ApiError && error.currentPlan) {
          const currentPlan = error.currentPlan;
          const shownBoards = plan.soleOwnerBoards.map((board) => board.id);
          setDecisions((previous) => mergeDecisions(previous, currentPlan));
          setNewBoards(currentPlan.soleOwnerBoards.filter((board) => !shownBoards.includes(board.id)).map((board) => board.id));
          setPlan(currentPlan);
          setOutdated((count) => count + 1);
          return;
        }
        switch (code) {
          case "SELF_DELETION":
            fail(t("Admin.UsersData.Delete.selfDeletion"));
            break;
          case "USER_IS_ADMIN":
            fail(t("Admin.UsersData.Delete.isAdmin"));
            break;
          case "BOARD_DECISION_MISSING":
            fail(t("Admin.UsersData.Delete.decisionMissing"));
            break;
          case "INVALID_NEW_OWNER":
            fail(t("Admin.UsersData.Delete.invalidNewOwner"));
            break;
          case "INVALID_TICKET_REF":
            fail(t("Admin.UsersData.ticketRefInvalid"), "ticketRef");
            break;
          case "INVALID_REASON":
            fail(t("Admin.UsersData.Delete.invalidReason"));
            break;
          case "USER_NOT_FOUND":
            fail(t("Admin.UsersData.notFound"));
            break;
          default:
            fail(t("Admin.UsersData.Delete.failed"));
        }
      })
      .finally(() => {
        deletingRef.current = false;
        setDeleting(false);
      });
  };

  const renderScope = (currentPlan: DeletionPlan) => {
    const {counts} = currentPlan;
    const otherBoards = Math.max(counts.boards - currentPlan.soleOwnerBoards.length, 0);
    return (
      <AdminCard title={t("Admin.UsersData.Delete.willBeDeleted")} titleId={`${ID}-scope`}>
        <div className="admin-users__card-text">
          <CountList
            plain
            items={[
              t("Admin.UsersData.Count.notes", {count: counts.notes}),
              t("Admin.UsersData.Count.votes", {count: counts.votes}),
              t("Admin.UsersData.Count.reactions", {count: counts.reactions}),
              t("Admin.UsersData.Count.templates", {count: counts.templates}),
            ]}
          />
          <p className="admin-users__text">{t("Admin.UsersData.Delete.signIn")}</p>
          {(counts.foreignVotesOnNotes > 0 || counts.foreignReactionsOnNotes > 0) && (
            <p className="admin-users__text">
              {t("Admin.UsersData.Delete.alsoRemoved", {
                votes: t("Admin.UsersData.Count.votes", {count: counts.foreignVotesOnNotes}),
                reactions: t("Admin.UsersData.Count.reactions", {count: counts.foreignReactionsOnNotes}),
                name,
                ...UNESCAPED,
              })}
            </p>
          )}
          {otherBoards > 0 && <p className="admin-users__text">{t("Admin.UsersData.Delete.otherBoards", {count: otherBoards, name, ...UNESCAPED})}</p>}
        </div>
      </AdminCard>
    );
  };

  const renderForm = (currentPlan: DeletionPlan) => (
    <form className="admin-users__delete-form" onSubmit={onSubmit} noValidate>
      {renderScope(currentPlan)}
      {outdated > 0 && (
        <div className="admin-users__warning" ref={warningRef} tabIndex={-1}>
          <WarningIcon className="admin-users__warning-icon" aria-hidden />
          <p>{t("Admin.UsersData.Delete.outdated")}</p>
        </div>
      )}
      {currentPlan.soleOwnerBoards.length > 0 && (
        <AdminCard title={t("Admin.UsersData.Delete.soleOwnerTitle", {name, ...UNESCAPED})} description={t("Admin.UsersData.Delete.soleOwnerDescription")} titleId={`${ID}-boards`}>
          <ul className="admin-users__list">
            {currentPlan.soleOwnerBoards.map((board) => (
              <SoleOwnerBoardDecision
                key={board.id}
                board={board}
                decision={decisions[board.id] ?? {}}
                isNew={newBoards.includes(board.id)}
                onChange={(decision) => setDecisions((previous) => ({...previous, [board.id]: decision}))}
              />
            ))}
          </ul>
        </AdminCard>
      )}
      <AdminCard title={t("Admin.UsersData.Delete.detailsTitle")} titleId={`${ID}-details`}>
        <div className="admin-users__card-text admin-users__fields">
          <div className="admin-users__field">
            <label htmlFor={`${ID}-reason`} className="admin-users__label">
              {t("Admin.UsersData.Delete.reason")}
            </label>
            <select id={`${ID}-reason`} className="admin-users__select" value={reason} required onChange={(event) => setReason(event.target.value as "" | UserDeletionReasonCode)}>
              <option value="">{t("Admin.UsersData.Reason.placeholder")}</option>
              {REASONS.map((code) => (
                <option key={code} value={code}>
                  {t(`Admin.UsersData.Reason.${code}`)}
                </option>
              ))}
            </select>
          </div>
          <TicketRefField id={`${ID}-ticket`} value={ticketRef} onChange={setTicketRef} error={errors.ticketRef} />
          <p className="admin-section__info">
            <InfoIcon aria-hidden />
            <span>{backupNoticeText(currentPlan.backupNotice)}</span>
          </p>
          <p className="admin-section__info">
            <InfoIcon aria-hidden />
            <span>{t("Admin.UsersData.Delete.audit")}</span>
          </p>
          <div className="admin-users__field">
            <label htmlFor={`${ID}-confirm`} className="admin-users__label">
              {t("Admin.UsersData.Delete.confirm")}
            </label>
            <input
              id={`${ID}-confirm`}
              type="text"
              className="admin-users__input"
              value={confirmation}
              onChange={(event) => setConfirmation(event.target.value)}
              autoComplete="off"
              spellCheck={false}
              aria-describedby={`${ID}-confirm-hint`}
            />
            <p id={`${ID}-confirm-hint`} className="admin-users__hint">
              {sharedName === false
                ? t("Admin.UsersData.Delete.confirmName", {expected: expectedConfirmation, ...UNESCAPED})
                : t("Admin.UsersData.Delete.confirmWithId", {expected: expectedConfirmation, ...UNESCAPED})}
            </p>
          </div>
        </div>
      </AdminCard>
      {errors.form && (
        <p className="admin-users__form-error" role="alert">
          {errors.form}
        </p>
      )}
      <div className="admin-users__footer">
        {!ready && (
          <p id={`${ID}-submit-hint`} className="admin-users__hint">
            {t("Admin.UsersData.Delete.submitHint")}
          </p>
        )}
        <Link to={userDetailPath(id)} state={backState} className={classNames("button", "button--secondary", "admin-users__button-link", getColorClassName("backlog-blue"))}>
          {t("Admin.UsersData.cancel")}
        </Link>
        <button
          type="submit"
          className={classNames("button", "button--primary", getColorClassName("planning-pink"), {"admin-users__submit--unavailable": !ready})}
          aria-disabled={!ready || undefined}
          aria-describedby={!ready ? `${ID}-submit-hint` : undefined}
          aria-busy={deleting || undefined}
        >
          {t("Admin.UsersData.Delete.submit")}
        </button>
      </div>
    </form>
  );

  const renderBlocked = (reasonOfBlock: "selfDeletion" | "isAdmin" | "notFound") => {
    if (reasonOfBlock === "isAdmin") {
      return (
        <p className="admin-users__blocked">
          {t("Admin.UsersData.Delete.isAdmin")}{" "}
          <Link to={ADMINISTRATORS_PATH} className="admin-users__inline-link">
            {t("Admin.UsersData.toAdministrators")}
          </Link>
        </p>
      );
    }
    return (
      <div className="admin-users__blocked">
        <p>{reasonOfBlock === "selfDeletion" ? t("Admin.UsersData.Delete.selfDeletion") : t("Admin.UsersData.notFound")}</p>
        <Link to={USERS_DATA_PATH} className="admin-users__back">
          <ArrowLeftIcon aria-hidden />
          {t("Admin.UsersData.backToSearch")}
        </Link>
      </div>
    );
  };

  const renderDone = (receipt: DeletionReceipt, alreadyDeleted: boolean) => (
    <>
      {alreadyDeleted && (
        <p className="admin-section__info admin-users__already-deleted">
          <InfoIcon aria-hidden />
          <span>{alreadyDeletedText(receipt)}</span>
        </p>
      )}
      <AuditReceipt receipt={receipt} title={t("Admin.UsersData.Delete.receiptTitle")} shortUserIds announceCopy focusTitleOnMount />
      <Link to={USERS_DATA_PATH} className="admin-users__back">
        <ArrowLeftIcon aria-hidden />
        {t("Admin.UsersData.Delete.toSearch")}
      </Link>
    </>
  );

  const renderContent = () => {
    switch (state.status) {
      case "loading":
        return <AdminLoading />;
      case "error":
        return <AdminLoadError message={t("Admin.UsersData.Delete.loadError")} onRetry={load} />;
      case "blocked":
        return renderBlocked(state.reason);
      case "done":
        return renderDone(state.receipt, state.alreadyDeleted);
      default:
        return plan ? renderForm(plan) : null;
    }
  };

  return (
    <section className="admin-section admin-users" aria-labelledby={`${ID}-title`}>
      <AdminPageHeader
        title={name ? t("Admin.UsersData.Delete.title", {name, ...UNESCAPED}) : t("Admin.UsersData.Delete.titleUnknown")}
        description={state.status === "form" ? t("Admin.UsersData.Delete.description") : undefined}
        titleId={`${ID}-title`}
      />
      <div className="admin-section__content">{renderContent()}</div>
    </section>
  );
};
