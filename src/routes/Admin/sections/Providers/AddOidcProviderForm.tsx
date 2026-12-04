import {ReactNode, useEffect, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import {useAppDispatch} from "store";
import {AdminProviderDto, createAuthProvider, testAuthProviderDiscovery} from "store/features/instanceSettings";
import {Button} from "components/Button";
import {DuplicateIcon, HiddenIcon, VisibleIcon} from "components/Icon";
import {TextInput, TextInputProps} from "components/TextInput";
import {TextInputAction} from "components/TextInputAction";
import {TextInputAdornment} from "components/TextInputAdornment";
import {TextInputLabel} from "components/TextInputLabel";
import {ValidationError} from "components/ValidationError";
import {TranslationKey} from "utils/i18n";
import {ADMIN_SECTIONS} from "../../sections";
import {deriveProviderId, isValidProviderId, PROVIDER_ID_MAX_LENGTH} from "./providerId";

type FieldName = "name" | "id" | "discoveryUrl" | "clientId" | "clientSecret";

const REQUIRED_FIELDS: FieldName[] = ["name", "id", "discoveryUrl", "clientId", "clientSecret"];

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

type TestState = {status: "idle" | "testing"} | {status: "ok"; issuer: string} | {status: "failed"; reason?: string};

const fieldId = (field: string) => `admin-oidc-provider-${field}`;

type AddOidcProviderFormProps = {
  redirectUriBase: string;
  onSaved: (provider: AdminProviderDto) => void;
  onCancel: () => void;
};

/**
 * Form to add a custom OpenID Connect provider. It is saved as a whole with its own button, because it contains a secret
 * and is only valid with all required fields. The secret is never shown again after saving: the form is closed and
 * starts empty the next time.
 */
export const AddOidcProviderForm = ({redirectUriBase, onSaved, onCancel}: AddOidcProviderFormProps) => {
  const {t} = useTranslation();
  const dispatch = useAppDispatch();
  const nameRef = useRef<HTMLInputElement>(null);
  const savingRef = useRef(false);

  const [values, setValues] = useState<Record<FieldName, string>>({name: "", id: "", discoveryUrl: "", clientId: "", clientSecret: ""});
  const [scopes, setScopes] = useState("");
  const [enabled, setEnabled] = useState(false);
  // once the admin typed an id, it is no longer derived from the name
  const [idTyped, setIdTyped] = useState(false);
  const [secretVisible, setSecretVisible] = useState(false);
  // fields whose input is checked; all of them after the first attempt to save
  const [checkedFields, setCheckedFields] = useState<FieldName[]>([]);
  const [serverErrors, setServerErrors] = useState<Partial<Record<FieldName, string>>>({});
  const [formError, setFormError] = useState<string>();
  const [testState, setTestState] = useState<TestState>({status: "idle"});
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    nameRef.current?.focus();
  }, []);

  const validate = (field: FieldName): string | undefined => {
    const value = values[field].trim();
    if (!value) return t("Admin.Providers.Form.required");
    if (field === "id" && !isValidProviderId(values.id)) return t("Admin.Providers.Form.idInvalid");
    return undefined;
  };

  const errorOf = (field: FieldName) => serverErrors[field] ?? (checkedFields.includes(field) ? validate(field) : undefined);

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
    if (field === "discoveryUrl") setTestState({status: "idle"});
    if (field === "name" || field === "id") setCopied(false);
  };

  const redirectUrl = values.id ? `${redirectUriBase}${values.id}/callback` : "";

  const copyRedirectUrl = async () => {
    await navigator.clipboard.writeText(redirectUrl);
    setCopied(true);
  };

  const testConnection = () => {
    const discoveryUrl = values.discoveryUrl.trim();
    if (!discoveryUrl) {
      setCheckedFields((previous) => [...previous, "discoveryUrl"]);
      document.getElementById(fieldId("discoveryUrl"))?.focus();
      return;
    }
    setTestState({status: "testing"});
    dispatch(testAuthProviderDiscovery(discoveryUrl))
      .unwrap()
      .then((result) => setTestState(result.ok ? {status: "ok", issuer: result.issuer} : {status: "failed", reason: result.error}))
      .catch(() => setTestState({status: "failed"}));
  };

  const save = () => {
    if (savingRef.current) return;
    setCheckedFields(REQUIRED_FIELDS);
    setFormError(undefined);

    const invalidField = REQUIRED_FIELDS.find((field) => serverErrors[field] ?? validate(field));
    if (invalidField) {
      document.getElementById(fieldId(invalidField))?.focus();
      return;
    }

    savingRef.current = true;
    dispatch(
      createAuthProvider({
        id: values.id,
        displayName: values.name.trim(),
        discoveryUrl: values.discoveryUrl.trim(),
        clientId: values.clientId.trim(),
        clientSecret: values.clientSecret,
        ...(scopes.trim() ? {scopes: scopes.trim()} : {}),
        enabled,
      })
    )
      .unwrap()
      .then(onSaved)
      .catch((code: string) => {
        savingRef.current = false;
        const fieldError = FIELD_ERRORS[code];
        if (fieldError) {
          setServerErrors((previous) => ({...previous, [fieldError.field]: t(fieldError.messageKey)}));
          document.getElementById(fieldId(fieldError.field))?.focus();
        } else {
          setFormError(t(FORM_ERRORS[code] ?? "Admin.Error.save"));
        }
      });
  };

  const renderTextField = (field: FieldName, label: string, {hint, input}: {hint?: string; input?: Partial<TextInputProps>} = {}) => {
    const id = fieldId(field);
    const error = errorOf(field);
    const hintId = hint ? `${id}-hint` : undefined;
    const errorId = error ? `${id}-error` : undefined;
    return (
      <div className="admin-oidc-form__field">
        <TextInputLabel label={label} htmlFor={id} />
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

  return (
    <div className="settings-dialog__group admin-oidc-form" role="group" aria-labelledby="admin-oidc-form-title">
      <h3 id="admin-oidc-form-title" className="admin-section__group-title">
        {t("Admin.Providers.Form.title")}
      </h3>

      {renderTextField("name", t("Admin.Providers.Form.name"), {input: {ref: nameRef}})}
      {renderTextField("id", t("Admin.Providers.Form.id"), {
        hint: t("Admin.Providers.Form.idHint"),
        input: {
          maxLength: PROVIDER_ID_MAX_LENGTH,
          spellCheck: false,
          autoCapitalize: "none",
        },
      })}
      {renderTextField("discoveryUrl", t("Admin.Providers.Form.discoveryUrl"), {input: {type: "text", inputMode: "url"}})}
      {renderTextField("clientId", t("Admin.Providers.Form.clientId"))}
      {renderTextField("clientSecret", t("Admin.Providers.Form.clientSecret"), {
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

      <div className="admin-oidc-form__field">
        <TextInputLabel label={t("Admin.Providers.Form.scopes")} htmlFor={fieldId("scopes")} />
        <TextInput id={fieldId("scopes")} value={scopes} onChange={(event) => setScopes(event.target.value)} placeholder="openid profile email" autoComplete="off" />
      </div>

      <div className="admin-oidc-form__field">
        <TextInputLabel label={t("Admin.Providers.Form.redirectUrl")} htmlFor={fieldId("redirectUrl")} />
        <TextInput
          id={fieldId("redirectUrl")}
          value={redirectUrl}
          readOnly
          actions={
            <TextInputAction title={t("Admin.Providers.Form.copyRedirectUrl")} onClick={copyRedirectUrl} disabled={!redirectUrl}>
              <DuplicateIcon />
            </TextInputAction>
          }
        />
        <span className="admin-oidc-form__hint" role="status">
          {copied ? t("Admin.Providers.Form.copied") : ""}
        </span>
      </div>

      <div className="admin-oidc-form__test">
        <Button color={ADMIN_SECTIONS.Providers.color} variant="secondary" small onClick={testConnection}>
          {t("Admin.Providers.Form.test")}
        </Button>
        <p className="admin-oidc-form__test-result" role="status">
          {renderTestResult()}
        </p>
      </div>
      <p className="admin-oidc-form__hint">{t("Admin.Providers.Form.testScope")}</p>

      <div className="admin-oidc-form__field">
        <label className="admin-oidc-form__checkbox">
          <input type="checkbox" checked={enabled} onChange={(event) => setEnabled(event.target.checked)} aria-describedby={fieldId("enabled-hint")} />
          {t("Admin.Providers.Form.enableNow")}
        </label>
        <p id={fieldId("enabled-hint")} className="admin-oidc-form__hint">
          {t("Admin.Providers.Form.enableNowHint")}
        </p>
      </div>

      {formError && <ValidationError>{formError}</ValidationError>}

      <div className="admin-oidc-form__actions">
        <Button color={ADMIN_SECTIONS.Providers.color} variant="secondary" onClick={onCancel}>
          {t("Admin.Providers.Form.cancel")}
        </Button>
        <Button color={ADMIN_SECTIONS.Providers.color} onClick={save}>
          {t("Admin.Providers.Form.save")}
        </Button>
      </div>
    </div>
  );
};
