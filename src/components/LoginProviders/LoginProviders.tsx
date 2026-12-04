import {Auth} from "utils/auth";
import {useTranslation} from "react-i18next";
import {AppleIcon, AzureIcon, GitHubIcon, GoogleIcon, MicrosoftIcon, OpenIDIcon} from "components/Icon";
import {useState, useRef, useEffect, FC, SVGProps} from "react";
import {useSize} from "utils/hooks/useSize";
import {useAppSelector} from "store";
import {LoginProvider} from "store/features/view/types";
import {TranslationKey} from "utils/i18n";
import {Button} from "../Button";
import "./LoginProviders.scss";

export interface LoginProvidersProps {
  originURL?: string;
}

type ProviderIcon = FC<SVGProps<SVGSVGElement>>;

// label and icon of the provider types the server knows; other types are shown with their display name
const PROVIDER_TYPES: Record<string, {labelKey: TranslationKey; icon: ProviderIcon}> = {
  GOOGLE: {labelKey: "LoginProviders.signInWithGoogle", icon: GoogleIcon},
  MICROSOFT: {labelKey: "LoginProviders.signInWithMicrosoft", icon: MicrosoftIcon},
  AZURE_AD: {labelKey: "LoginProviders.signInWithAzureAd", icon: AzureIcon},
  APPLE: {labelKey: "LoginProviders.signInWithApple", icon: AppleIcon},
  OIDC: {labelKey: "LoginProviders.signInWithOIDC", icon: OpenIDIcon},
  GITHUB: {labelKey: "LoginProviders.signInWithGitHub", icon: GitHubIcon},
};

type ProviderButton = {
  id: string;
  label: string;
  // visible text of providers that cannot be told apart by their icon (custom providers); they are never shown icon-only
  name?: string;
  icon: ProviderIcon;
};

export const LoginProviders = ({originURL = window.location.href}: LoginProvidersProps) => {
  const {t} = useTranslation();
  const loginProviders = useAppSelector((state) => state.view.loginProviders);

  const [isCompact, setIsCompact] = useState(false);
  const containerRef = useRef<HTMLDivElement>(null);
  const ghostRef = useRef<HTMLSpanElement>(null);

  // the id is a path segment of the login URL
  const signIn = (providerId: string) => async () => {
    await Auth.signInWithAuthProvider(encodeURIComponent(providerId), originURL);
  };

  const buttons: ProviderButton[] = loginProviders.map((provider: LoginProvider) => {
    const knownType = PROVIDER_TYPES[provider.type];
    const name = provider.displayName || (knownType ? undefined : provider.id);
    return {
      id: provider.id,
      // React escapes the text, so names like "R&D" must not be escaped by i18next as well
      label: name ? t("LoginProviders.signInWith", {name, interpolation: {escapeValue: false}}) : t(knownType!.labelKey),
      name,
      icon: knownType?.icon ?? OpenIDIcon,
    };
  });

  const containerSize = useSize(containerRef);
  const ghostSize = useSize(ghostRef);

  useEffect(() => {
    if (containerSize && ghostSize) {
      setIsCompact(ghostSize.width > containerSize.width);
    }
  }, [containerSize, ghostSize]);

  if (buttons.length === 0) return null;

  const [primaryProvider, ...secondaryProviders] = buttons;

  const renderProviderButton = ({id, label, name, icon: Icon}: ProviderButton, compact: boolean) => {
    if (compact && name) {
      return (
        <Button
          id={id}
          key={id}
          className="login-providers__named-button"
          color="backlog-blue"
          onClick={signIn(id)}
          icon={<Icon className="login-providers__icon" aria-hidden />}
          iconPosition="left"
          variant="ghost"
          title={label}
        >
          {name}
        </Button>
      );
    }
    return compact ? (
      <Button
        id={id}
        key={id}
        className="login-providers__button"
        color="backlog-blue"
        onClick={signIn(id)}
        icon={<Icon className="login-providers__icon" />}
        variant="ghost"
        hideLabel
      >
        {label}
      </Button>
    ) : (
      <Button
        id={id}
        key={id}
        className="login-providers__primary-button"
        color="backlog-blue"
        onClick={signIn(id)}
        icon={
          <span className="login-providers__icon-circle">
            <Icon className="login-providers__icon" />
          </span>
        }
        iconPosition="left"
      >
        <span className="login-providers__primary-label">{label}</span>
      </Button>
    );
  };

  return (
    <div className="login-providers">
      <div className="primary-provider-wrapper" ref={containerRef}>
        {/* invisible measurer to decide whether the label fits */}
        <span ref={ghostRef} className="ghost-measurer" aria-hidden="true">
          {primaryProvider.label}
        </span>
        {renderProviderButton(primaryProvider, isCompact)}
      </div>

      {secondaryProviders.map((provider) => renderProviderButton(provider, true))}
    </div>
  );
};
