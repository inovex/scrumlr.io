import {ScrumlrLogo} from "components/ScrumlrLogo";
import "./Homepage.scss";
import {Trans, useTranslation, withTranslation} from "react-i18next";
import German from "assets/flags/DE.svg?react";
import English from "assets/flags/US.svg?react";
import French from "assets/flags/FR.svg?react";
import Spanish from "assets/flags/ES.svg?react";
import {ArrowRightIcon, LogoutIcon} from "components/Icon";
import {Link, useNavigate} from "react-router";
import {AppInfo} from "components/AppInfo";
import {HeroIllustration} from "components/HeroIllustration";
import {useAppDispatch, useAppSelector} from "store";
import {Toast} from "utils/Toast";
import {useEffect, useState} from "react";
import {setLanguage, signOut} from "store/features";
import {InovexAnchor} from "./InovexAnchor";
import {SHOW_LEGAL_DOCUMENTS} from "../../config";
import {Button} from "components/Button";
import {Dropdown} from "components/Dropdown/Dropdown";

export const Homepage = withTranslation()(() => {
  const {i18n} = useTranslation();
  const navigate = useNavigate();
  const {user} = useAppSelector((state) => state.auth);
  const currentLanguage = useAppSelector((state) => state.view.language);
  const dispatch = useAppDispatch();
  const [isLanguageDropdownOpen, setLanguageDropdownOpen] = useState(false);
  // the operator deleted the account of the person; read once, the parameter is removed from the address below
  const [accountDeleted] = useState(() => new URLSearchParams(window.location.search).get("accountDeleted") === "true");

  const currentYear = new Date().getFullYear();

  const changeLanguage = (language: string) => {
    dispatch(setLanguage(language));
    setLanguageDropdownOpen(false);
  };

  const onLogout = () => {
    dispatch(signOut());
  };

  useEffect(() => {
    const searchParams = new URLSearchParams(window.location.search);
    const boardDeleted = searchParams.get("boardDeleted");

    if (boardDeleted) {
      Toast.info({
        title: i18n.t("Error.boardDeleted"),
      });

      queueMicrotask(() => {
        searchParams.delete("boardDeleted");
        const newSearch = searchParams.toString();
        const newUrl = window.location.pathname + (newSearch ? `?${newSearch}` : "");
        window.history.replaceState({}, document.title, newUrl);
      });
    }
  }, [i18n]);

  const authChecked = useAppSelector((state) => state.auth.initializationSucceeded !== null);

  // the parameter stays until the signed in user was checked: that check fails for the deleted account and must not
  // send the person here a second time
  useEffect(() => {
    if (!accountDeleted || !authChecked) return;
    queueMicrotask(() => {
      const searchParams = new URLSearchParams(window.location.search);
      searchParams.delete("accountDeleted");
      const newSearch = searchParams.toString();
      window.history.replaceState({}, document.title, window.location.pathname + (newSearch ? `?${newSearch}` : ""));
    });
  }, [accountDeleted, authChecked]);

  return (
    <div className="homepage">
      <div className="homepage__hero">
        <header className="homepage__header">
          <ScrumlrLogo className="homepage__logo" />

          <ul className="homepage__settings">
            <li>
              <Dropdown
                open={isLanguageDropdownOpen}
                options={[
                  {key: "de", label: i18n.t("Language.german"), icon: <German className="homepage__language-icon" aria-hidden />},
                  {key: "en", label: i18n.t("Language.english"), icon: <English className="homepage__language-icon" aria-hidden />},
                  {key: "fr", label: i18n.t("Language.french"), icon: <French className="homepage__language-icon" aria-hidden />},
                  {key: "es", label: i18n.t("Language.spanish"), icon: <Spanish className="homepage__language-icon" aria-hidden />},
                ]}
                activeKey={currentLanguage ?? "en"}
                onToggleMenu={() => setLanguageDropdownOpen((open) => !open)}
                onSelect={changeLanguage}
              />
            </li>

            {!!user && (
              <li>
                <button onClick={onLogout} className={"homepage__logout-container"}>
                  <LogoutIcon className="homepage__logout-icon" />
                  <div className="homepage__logout-button-text">Logout</div>
                </button>
              </li>
            )}
          </ul>
        </header>

        {/* a status, not an error: the person can start again, e.g. as guest */}
        <div className="homepage__notice-region" role="status">
          {accountDeleted && <p className="homepage__notice">{i18n.t("Homepage.accountDeleted")}</p>}
        </div>

        <div className="homepage__hero-content-wrapper">
          <div className="homepage__hero-content">
            <main className="homepage__main">
              <h1 className="homepage__hero-title">
                <Trans
                  i18nKey="Homepage.teaserTitle"
                  components={{team: <span className="homepage__hero-title-team" />, retrospective: <span className="homepage__hero-title-retrospective" />}}
                />
              </h1>
              <p className="homepage__hero-text">
                <Trans i18nKey="Homepage.teaserText" />
              </p>

              <Button onClick={() => navigate("/new")} className="homepage__start-button" icon={<ArrowRightIcon className="homepage__proceed-icon" />} iconPosition="right">
                <Trans i18nKey="Homepage.startButton" />
              </Button>
            </main>

            <HeroIllustration className="homepage__illustration" />
          </div>
        </div>
      </div>

      <footer className="homepage__footer">
        <AppInfo className="homepage__app-info" />

        <div className="homepage__footer-developers">
          <span>
            <Trans
              i18nKey="Homepage.developers"
              components={{
                inovex: <InovexAnchor />,
              }}
              values={{currentYear}}
            />
          </span>
        </div>

        {SHOW_LEGAL_DOCUMENTS && (
          <ul className="homepage__footer-links">
            <li className="homepage__footer-link">
              <Link to="/legal/privacyPolicy" target="_blank">
                <Trans i18nKey="Homepage.privacyPolicy" />
              </Link>
            </li>
            <li className="homepage__footer-link">
              <Link to="/legal/cookiePolicy" target="_blank">
                <Trans i18nKey="Homepage.cookiePolicy" />
              </Link>
            </li>
            <li className="homepage__footer-link">
              <Link to="/legal/termsAndConditions" target="_blank">
                <Trans i18nKey="Homepage.terms" />
              </Link>
            </li>
          </ul>
        )}
      </footer>
    </div>
  );
});
