// external
import {useState} from "react";
import {Link, useLocation, useNavigate} from "react-router";
import {Trans, useTranslation} from "react-i18next";
import classNames from "classnames";
// internal
import {useAppSelector} from "store";
import {Auth} from "utils/auth";
import {getRandomName} from "utils/random";
// components
import {Background} from "components/Background";
import {Button} from "components/Button";
import {HeaderBar} from "components/HeaderBar";
import {RefreshIcon, MarkAsDoneIcon} from "components/Icon";
import {Input} from "components/Input/Input";
import {LoginProviders} from "components/LoginProviders";
import {ValidationError} from "components/ValidationError";
// assets
import StanCoffeeDark from "assets/stan/Stan_Hanging_With_Coffee_Cropped_Dark.svg";
import StanCoffeeLight from "assets/stan/Stan_Hanging_With_Coffee_Cropped_Light.svg";
import StanOkayDark from "assets/stan/Stan_Okay_Cutted_Darkblue_Shirt.svg";
import StanOkayLight from "assets/stan/Stan_Okay_Cutted_White_Shirt.svg";
// styles
import "./LoginBoard.scss";

interface LocationState {
  from: {pathname: string};
}

const DEFAULT_REDIRECT_PATH = "/boards/templates";

const TERMS_LINKS = {
  terms: <Link to="/legal/termsAndConditions" target="_blank" />,
  privacy: <Link to="/legal/privacyPolicy" target="_blank" />,
};

export const LoginBoard = () => {
  const {t} = useTranslation();
  const navigate = useNavigate();
  const location = useLocation();
  const loginFeatures = t("LoginBoard.loginFeatures", {returnObjects: true});

  const anonymousLoginDisabled = useAppSelector((state) => state.view.anonymousLoginDisabled);
  // all enabled providers including custom ones; the legacy `enabledAuthProvider` list does not contain custom providers
  const loginProviders = useAppSelector((state) => state.view.loginProviders);
  const providersAvailable = loginProviders.length > 0;

  const [displayName, setDisplayName] = useState(getRandomName());
  const [showAnonymousContent, setShowAnonymousContent] = useState(false);

  const redirectPath = (location.state as LocationState)?.from?.pathname || DEFAULT_REDIRECT_PATH;

  async function handleAnonymousLogin() {
    if (!displayName) return; // Basic safety check
    await Auth.signInAnonymously(displayName);
    navigate(redirectPath, {replace: true});
  }

  /**
   * Logic Section: Providers
   * Flattened logic:
   * 1. If providers exist -> Show Features, Providers, and Divider (if anonymous login is enabled).
   * 2. If no providers AND anonymous login disabled -> Show Error.
   * 3. If no providers AND anonymous login enabled -> Show Anonymous Subtitle.
   */
  const renderProvidersSectionContent = () => {
    if (providersAvailable) {
      return (
        <>
          <h1>{t("LoginBoard.subtitleLogin")}</h1>
          <div className="login-board__features">
            {loginFeatures.map((feature, index) => (
              <div key={`${feature}-${index}`} className="login-board__feature">
                <MarkAsDoneIcon className="login-board__feature-icon" />
                <span>{feature}</span>
              </div>
            ))}
          </div>
          <LoginProviders originURL={`${window.location.origin}${redirectPath}`} />
        </>
      );
    }

    if (anonymousLoginDisabled) {
      return <ValidationError>{t("LoginBoard.noLoginAvailable")}</ValidationError>;
    }

    return <h1>{t("LoginBoard.subtitleAnonymous")}</h1>;
  };

  /**
   * Logic Section: Divider
   * Flattened logic:
   * If provider exist AND anonymous login enabled -> show devider
   * Else show nothing
   */
  const renderDivider = () => {
    if (providersAvailable && !anonymousLoginDisabled) {
      return <hr className="login-board__divider" data-label={t("LoginBoard.dividerWord")} />;
    }
    return null;
  };

  /**
   * Logic Section: Anonymous Form
   * Flattened logic:
   * 1. If anonymous login disabled -> Return nothing.
   * 2. Render Toggle.
   * 3. If toggle active -> Render Inputs.
   */
  const renderAnonymousSectionContent = () => {
    if (anonymousLoginDisabled) return null;

    return (
      <>
        <p
          // eslint-disable-next-line jsx-a11y/no-noninteractive-element-to-interactive-role -- styled as text, but has to behave like a button
          role="button"
          aria-expanded={showAnonymousContent}
          tabIndex={showAnonymousContent ? -1 : 0} // Remove from tab order if already active
          className={classNames("login-board__anonymous-toggle", {
            "login-board__anonymous-toggle--active": showAnonymousContent,
          })}
          data-cy="login-board__anonymous-toggle"
          onClick={() => !showAnonymousContent && setShowAnonymousContent(true)}
          onKeyDown={(e) => {
            if ((e.key === "Enter" || e.key === " ") && !showAnonymousContent) {
              setShowAnonymousContent(true);
            }
          }}
          style={{cursor: showAnonymousContent ? "default" : "pointer"}}
        >
          {t("LoginBoard.anonymousLogin")}
        </p>

        {showAnonymousContent && (
          <div className="login-board__anonymous-content">
            <div className="login-board__input-wrapper input-linked-hover">
              <Input type="text" height="small" input={displayName} setInput={setDisplayName} maxLength={64} onSubmit={handleAnonymousLogin} dataCy="login-board__username" />
              <Button
                variant="ghost"
                color="backlog-blue"
                onClick={() => setDisplayName(getRandomName())}
                title={t("LoginBoard.generateRandomName")}
                icon={<RefreshIcon />}
                hideLabel
              />
            </div>
            <Button className="login-board__anonymous-login-button" onClick={handleAnonymousLogin} disabled={!displayName} testId="login-board__anonymous-login-button">
              {t("LoginBoard.login")}
            </Button>
          </div>
        )}
      </>
    );
  };

  return (
    <Background>
      <div className="login-board">
        <HeaderBar renderTitle={() => t("LoginBoard.title")} loginBoard />
        <div className="login-board__wrapper">
          <div className="login-board__card">
            {/* Stan Images - Left */}
            <div className="login-board__stan-container login-board__stan-container--left">
              <img className="login-board__stan login-board__stan--dark" src={StanCoffeeDark} alt="Stan hanging with coffee" />
              <img className="login-board__stan login-board__stan--light" src={StanCoffeeLight} alt="Stan hanging with coffee" />
            </div>
            {/* Stan Images - Right */}
            <div className="login-board__stan-container login-board__stan-container--right">
              <img className="login-board__stan login-board__stan--dark" src={StanOkayDark} alt="Stan showing okay sign" />
              <img className="login-board__stan login-board__stan--light" src={StanOkayLight} alt="Stan showing okay sign" />
            </div>

            <div className="login-board__form-wrapper">
              <div className="login-board__form">
                {/* Providers Section */}
                <div className="login-board__providers-section">{renderProvidersSectionContent()}</div>

                {/* Divider Section */}
                <div className="login-board__divider-section">{renderDivider()}</div>

                {/* Anonymous Section */}
                <div className="login-board__anonymous-section">{renderAnonymousSectionContent()}</div>
              </div>

              {/* Footer Terms */}
              <span className="login-board__terms-label">
                <Trans i18nKey="LoginBoard.acceptTerms" components={TERMS_LINKS} />
              </span>
            </div>
          </div>
        </div>
      </div>
    </Background>
  );
};
