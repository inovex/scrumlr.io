import {ReactNode, useEffect, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import {useAppDispatch} from "store";
import {AdminProviderDto, createAuthProvider, testAuthProviderDiscovery} from "store/features/instanceSettings";
import {Button} from "components/Button";
import {ConfirmationDialog} from "components/ConfirmationDialog";
import {ArrowDownIcon, DuplicateIcon, HiddenIcon, LockClosedIcon, VisibleIcon, WarningIcon} from "components/Icon";
import {TextInput, TextInputProps} from "components/TextInput";
import {TextInputAction} from "components/TextInputAction";
import {TextInputAdornment} from "components/TextInputAdornment";
import {TextInputLabel} from "components/TextInputLabel";
import {ValidationError} from "components/ValidationError";
import {TranslationKey} from "utils/i18n";
import {AdminCard} from "../../components/AdminCard";
import {useUnsavedChangesGuard} from "../../components/UnsavedChanges/useUnsavedChangesGuard";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import {deriveProviderId, isValidProviderId, PROVIDER_ID_MAX_LENGTH} from "./providerId";

type FieldName = "name" | "id" | "discoveryUrl" | "clientId" | "clientSecret";

// in the order of the form
const REQUIRED_FIELDS: FieldName[] = ["name", "id", "discoveryUrl", "clientId", "clientSecret"];

const FIELD_LABEL_KEYS: Record<FieldName, TranslationKey> = {
  name: "Admin.Providers.Form.name",
  id: "Admin.Providers.Form.id",
  discoveryUrl: "Admin.Providers.Form.discoveryUrl",
  clientId: "Admin.Providers.Form.clientId",
  clientSecret: "Admin.Providers.Form.clientSecret",
};

// rejections of the server that belong to a single field
const FIELD_ERRORS: Partial<Record<string, {field: FieldName; messageKey: TranslationKey}>> = {
  PROVIDER_ID_INVALID: {field: "id", messageKey: "Admin.Providers.Form.idInvalid"},
  PROVIDER_ID_TAKEN: {field: "id", messageKey: "Admin.Providers.Form.idTaken"},
  PROVIDER_ID_RESERVED: {field: "id", messageKey: "Admin.Providers.Form.idReserved"},
  DISCOVERY_FAILED: {field: "discoveryUrl", messageKey: "Admin.Providers.Form.discoveryFailed"},
};

const FORM_ERRORS: Partial<Record<string, TranslationKey>> = {
  CUSTOM_PROVIDERS_UNAVAILABLE: "Admin.Providers.customUnavailable",
};

// the result of a test belongs to the discovery URL that was tested
type TestState = {status: "idle"} | {status: "testing"; url: string} | {status: "ok"; url: string; issuer: string} | {status: "failed"; url: string; reason?: string};

const fieldId = (field: string) => `admin-oidc-provider-${field}`;

type AddOidcProviderFormProps = {
  redirectUriBase: string;
  onSaved: (provider: AdminProviderDto) => void;
  onCancel: () => void;
};

/**
 * Form to add a custom OpenID Connect provider: the redirect URL to register on top, then display, connection and options.
 * It is saved as a whole, because it contains a secret and is only valid with all required fields. The secret is never
 * shown again after saving: the page is left and the form starts empty the next time.
 * Leaving with entries asks whether to discard them (also when the browser tab is closed or reloaded).
 */
export const AddOidcProviderForm = ({redirectUriBase, onSaved, onCancel}: AddOidcProviderFormProps) => {
  const {t} = useTranslation();
  const dispatch = useAppDispatch();
  const savingRef = useRef(false);
  // shown at the save button; the ref guards against a second click before the next render
  const [saving, setSaving] = useState(false);
  const summaryRef = useRef<HTMLDivElement>(null);

  const [values, setValues] = useState<Record<FieldName, string>>({name: "", id: "", discoveryUrl: "", clientId: "", clientSecret: ""});
  const [scopes, setScopes] = useState("");
  const [enabled, setEnabled] = useState(false);
  // once the admin typed an id, it is no longer derived from the name
  const [idTyped, setIdTyped] = useState(false);
  const [secretVisible, setSecretVisible] = useState(false);
  const [advancedOpen, setAdvancedOpen] = useState(false);
  // all fields are checked once the admin tried to save
  const [attempted, setAttempted] = useState(false);
  const [serverErrors, setServerErrors] = useState<Partial<Record<FieldName, string>>>({});
  const [formError, setFormError] = useState<string>();
  const [testState, setTestState] = useState<TestState>({status: "idle"});
  const [copied, setCopied] = useState(false);
  const [confirmDiscard, setConfirmDiscard] = useState(false);
  // the page is only left after the dialog was closed and has returned the focus (deferred by its focus lock),
  // so the dialog doesn't move the focus away on the next page
  const [discarded, setDiscarded] = useState(false);
  // incremented to move the focus to the summary of the problems after it was rendered
  const [summaryFocus, setSummaryFocus] = useState(0);

  const discoveryUrl = values.discoveryUrl.trim();
  const dirty = Object.values(values).some((value) => value !== "") || scopes !== "" || enabled;
  // the provider can only be shown right away once its discovery URL was tested successfully
  const canEnable = testState.status === "ok" && testState.url === discoveryUrl;

  // links within the administration ask before the entries are lost, the browser asks before the tab is closed or reloaded
  const leaveDialog = useUnsavedChangesGuard(dirty && !saving);

  useEffect(() => {
    if (!discarded) return undefined;
    const timeout = setTimeout(onCancel);
    return () => clearTimeout(timeout);
  }, [discarded, onCancel]);

  useEffect(() => {
    if (summaryFocus > 0) summaryRef.current?.focus();
  }, [summaryFocus]);

  const validate = (field: FieldName): string | undefined => {
    if (!values[field].trim()) return t("Admin.Providers.Form.required");
    if (field === "id" && !isValidProviderId(values.id)) return t("Admin.Providers.Form.idInvalid");
    return undefined;
  };

  const errorOf = (field: FieldName) => serverErrors[field] ?? (attempted ? validate(field) : undefined);
  const invalidFields = REQUIRED_FIELDS.filter((field) => errorOf(field));

  const change = (field: FieldName, value: string) => {
    setValues((previous) => {
      const next = {...previous, [field]: value};
      if (field === "name" && !idTyped) next.id = deriveProviderId(value);
      return next;
    });
    if (field === "id") setIdTyped(true);
    // a rejection of the server refers to the value that was sent, so it is dropped when the value changes
    setServerErrors((previous) => {
      const next = {...previous};
      delete next[field];
      if (field === "name" && !idTyped) delete next.id;
      return next;
    });
    if (field === "discoveryUrl") setEnabled(false);
    if (field === "name" || field === "id") setCopied(false);
  };

  const redirectUrl = values.id ? `${redirectUriBase}${values.id}/callback` : "";

  const copyRedirectUrl = async () => {
    await navigator.clipboard.writeText(redirectUrl);
    setCopied(true);
  };

  const testConnection = () => {
    if (!discoveryUrl) {
      document.getElementById(fieldId("discoveryUrl"))?.focus();
      return;
    }
    const url = discoveryUrl;
    setTestState({status: "testing", url});
    dispatch(testAuthProviderDiscovery(url))
      .unwrap()
      .then((result) => setTestState(result.ok ? {status: "ok", url, issuer: result.issuer} : {status: "failed", url, reason: result.error}))
      .catch(() => setTestState({status: "failed", url}));
  };

  const save = () => {
    if (savingRef.current) return;
    setAttempted(true);
    setFormError(undefined);

    if (REQUIRED_FIELDS.some((field) => serverErrors[field] ?? validate(field))) {
      setSummaryFocus((previous) => previous + 1);
      return;
    }

    savingRef.current = true;
    setSaving(true);
    dispatch(
      createAuthProvider({
        id: values.id,
        displayName: values.name.trim(),
        discoveryUrl,
        clientId: values.clientId.trim(),
        clientSecret: values.clientSecret,
        ...(scopes.trim() ? {scopes: scopes.trim()} : {}),
        enabled: enabled && canEnable,
      })
    )
      .unwrap()
      .then(onSaved)
      .catch((code: string) => {
        savingRef.current = false;
        setSaving(false);
        const fieldError = FIELD_ERRORS[code];
        if (fieldError) {
          setServerErrors((previous) => ({...previous, [fieldError.field]: t(fieldError.messageKey)}));
          setSummaryFocus((previous) => previous + 1);
        } else {
          setFormError(t(FORM_ERRORS[code] ?? "Admin.Error.save"));
        }
      });
  };

  const cancel = () => {
    if (dirty) {
      setConfirmDiscard(true);
    } else {
      onCancel();
    }
  };

  const renderTextField = (field: FieldName, {hint, input, addon}: {hint?: string; input?: Partial<TextInputProps>; addon?: ReactNode} = {}) => {
    const id = fieldId(field);
    const error = errorOf(field);
    const hintId = hint ? `${id}-hint` : undefined;
    const errorId = error ? `${id}-error` : undefined;
    const textInput = (
      <TextInput
        id={id}
        value={values[field]}
        onChange={(event) => change(field, event.target.value)}
        aria-required
        aria-invalid={error ? true : undefined}
        aria-describedby={[hintId, errorId].filter(Boolean).join(" ") || undefined}
        autoComplete="off"
        {...input}
      />
    );
    return (
      <div className="admin-oidc-form__field">
        <TextInputLabel label={t(FIELD_LABEL_KEYS[field])} htmlFor={id} />
        {addon ? (
          <div className="admin-oidc-form__with-addon">
            {textInput}
            {addon}
          </div>
        ) : (
          textInput
        )}
        {hint && (
          <p id={hintId} className="admin-oidc-form__hint">
            {hint}
          </p>
        )}
        {error && (
          <span id={errorId}>
            <ValidationError>{error}</ValidationError>
          </span>
        )}
      </div>
    );
  };

  const renderTestResult = (): ReactNode => {
    // a result belongs to the URL that was tested and is outdated once the URL changes
    if (testState.status === "idle" || testState.url !== discoveryUrl) return null;
    switch (testState.status) {
      case "testing":
        return t("Admin.Providers.Form.testing");
      case "ok":
        return (
          <>
            <span className="admin-oidc-form__test-ok">{t("Admin.Providers.Form.testOk")}</span>{" "}
            <span>
              {t("Admin.Providers.Form.issuer")}: <code>{testState.issuer}</code>
            </span>
          </>
        );
      case "failed":
        return testState.reason ? t("Admin.Providers.Form.testFailed", {reason: testState.reason, interpolation: {escapeValue: false}}) : t("Admin.Providers.Form.testError");
      default:
        return null;
    }
  };

  const enableHintId = fieldId("enabled-hint");
  const enableLockedId = fieldId("enabled-locked");

  return (
    <div className="admin-oidc-form">
      {attempted && invalidFields.length > 0 && (
        <div className="admin-oidc-form__summary" role="alert" tabIndex={-1} ref={summaryRef}>
          <p className="admin-oidc-form__summary-title">
            <WarningIcon className="admin-oidc-form__inline-icon" aria-hidden />
            {t("Admin.Providers.Form.errorSummary")}
          </p>
          <ul className="admin-oidc-form__summary-list">
            {invalidFields.map((field) => (
              <li key={field}>
                <button type="button" className="admin-oidc-form__summary-link" onClick={() => document.getElementById(fieldId(field))?.focus()}>
                  {t(FIELD_LABEL_KEYS[field])}
                </button>
                : {errorOf(field)}
              </li>
            ))}
          </ul>
        </div>
      )}
      {formError && (
        <div className="admin-oidc-form__summary" role="alert">
          <p className="admin-oidc-form__summary-title">
            <WarningIcon className="admin-oidc-form__inline-icon" aria-hidden />
            {formError}
          </p>
        </div>
      )}

      <AdminCard className="admin-oidc-form__card">
        <div className="admin-oidc-form__field">
          <TextInputLabel label={t("Admin.Providers.Form.redirectUrl")} htmlFor={fieldId("redirectUrl")} />
          <TextInput
            id={fieldId("redirectUrl")}
            value={redirectUrl}
            // without an identifier, the field shows where it goes
            placeholder={`${redirectUriBase}<identifier>/callback`}
            readOnly
            aria-describedby={[!redirectUrl && fieldId("redirectUrl-missing"), fieldId("redirectUrl-hint")].filter(Boolean).join(" ")}
            actions={
              <TextInputAction title={t("Admin.Providers.Form.copyRedirectUrl")} onClick={copyRedirectUrl} disabled={!redirectUrl}>
                <DuplicateIcon />
              </TextInputAction>
            }
          />
          {!redirectUrl && (
            <p id={fieldId("redirectUrl-missing")} className="admin-oidc-form__hint">
              {t("Admin.Providers.Form.redirectUrlMissingId")}
            </p>
          )}
          <p id={fieldId("redirectUrl-hint")} className="admin-oidc-form__hint">
            {t("Admin.Providers.Form.redirectUrlHint")}
          </p>
          <span className="admin-oidc-form__hint" role="status">
            {copied ? t("Admin.Providers.Form.copied") : ""}
          </span>
        </div>
      </AdminCard>

      <AdminCard className="admin-oidc-form__card">
        <fieldset className="admin-oidc-form__fieldset">
          <legend className="admin-oidc-form__legend">{t("Admin.Providers.Form.display")}</legend>
          {renderTextField("name")}
          {renderTextField("id", {
            hint: t("Admin.Providers.Form.idHint"),
            input: {maxLength: PROVIDER_ID_MAX_LENGTH, spellCheck: false, autoCapitalize: "none"},
          })}
        </fieldset>
      </AdminCard>

      <AdminCard className="admin-oidc-form__card">
        <fieldset className="admin-oidc-form__fieldset">
          <legend className="admin-oidc-form__legend">{t("Admin.Providers.Form.connection")}</legend>
          {renderTextField("discoveryUrl", {
            input: {type: "text", inputMode: "url"},
            addon: (
              <Button color={ADMIN_ACCENT_COLOR} variant="secondary" small onClick={testConnection}>
                {t("Admin.Providers.Form.test")}
              </Button>
            ),
          })}
          <p className="admin-oidc-form__test-result" role="status">
            {renderTestResult()}
          </p>
          {renderTextField("clientId")}
          {renderTextField("clientSecret", {
            hint: t("Admin.Providers.Form.testScope"),
            input: {
              type: secretVisible ? "text" : "password",
              autoComplete: "new-password",
              rightAdornment: (
                <TextInputAdornment title={t("Admin.Providers.Form.toggleSecret")} aria-pressed={secretVisible} onClick={() => setSecretVisible(!secretVisible)}>
                  {secretVisible ? <VisibleIcon /> : <HiddenIcon />}
                </TextInputAdornment>
              ),
            },
          })}

          <button
            type="button"
            className="admin-oidc-form__disclosure"
            aria-expanded={advancedOpen}
            aria-controls={fieldId("advanced")}
            onClick={() => setAdvancedOpen(!advancedOpen)}
          >
            <ArrowDownIcon className="admin-oidc-form__disclosure-icon" aria-hidden />
            {t("Admin.Providers.Form.advanced")}
          </button>
          {advancedOpen && (
            <div id={fieldId("advanced")} className="admin-oidc-form__field">
              <TextInputLabel label={t("Admin.Providers.Form.scopes")} htmlFor={fieldId("scopes")} />
              <TextInput id={fieldId("scopes")} value={scopes} onChange={(event) => setScopes(event.target.value)} placeholder="openid profile email" autoComplete="off" />
            </div>
          )}
        </fieldset>
      </AdminCard>

      <AdminCard className="admin-oidc-form__card">
        <fieldset className="admin-oidc-form__fieldset">
          <legend className="admin-oidc-form__legend">{t("Admin.Providers.Form.options")}</legend>
          <div className="admin-oidc-form__field">
            <label className={canEnable ? "admin-oidc-form__checkbox" : "admin-oidc-form__checkbox admin-oidc-form__checkbox--locked"}>
              <input
                type="checkbox"
                checked={enabled && canEnable}
                // stays focusable while it can't be chosen, so the reason can be read
                aria-disabled={!canEnable || undefined}
                aria-describedby={canEnable ? enableHintId : `${enableLockedId} ${enableHintId}`}
                onChange={(event) => {
                  if (canEnable) setEnabled(event.target.checked);
                }}
              />
              {t("Admin.Providers.Form.enableNow")}
            </label>
            {!canEnable && (
              <p id={enableLockedId} className="admin-oidc-form__locked">
                <LockClosedIcon className="admin-oidc-form__inline-icon" aria-hidden />
                {t("Admin.Providers.Form.enableNowLocked")}
              </p>
            )}
            <p id={enableHintId} className="admin-oidc-form__hint">
              {t("Admin.Providers.Form.enableNowHint")}
            </p>
          </div>
        </fieldset>
      </AdminCard>

      <div className="admin-oidc-form__footer">
        <Button color={ADMIN_ACCENT_COLOR} variant="secondary" onClick={cancel}>
          {t("Admin.Providers.Form.cancel")}
        </Button>
        {saving && (
          <span className="admin-oidc-form__saving" role="status">
            <span className="admin-oidc-form__spinner" aria-hidden />
            {t("Admin.Status.saving")}
          </span>
        )}
        <Button color={ADMIN_ACCENT_COLOR} onClick={save} busy={saving}>
          {t("Admin.Providers.Form.save")}
        </Button>
      </div>
      {leaveDialog}

      {confirmDiscard && (
        <ConfirmationDialog
          title={t("Admin.Providers.Form.discardTitle")}
          text={t("Admin.Providers.Form.discardText")}
          variant="danger"
          onAccept={() => {
            setConfirmDiscard(false);
            setDiscarded(true);
          }}
          onAcceptLabel={t("Admin.Providers.Form.discard")}
          onDecline={() => setConfirmDiscard(false)}
          onDeclineLabel={t("Admin.Providers.Form.keepEditing")}
        />
      )}
    </div>
  );
};
