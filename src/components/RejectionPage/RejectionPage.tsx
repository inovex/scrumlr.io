import {useTranslation} from "react-i18next";
import {useEffect, useState, useRef, useCallback} from "react";
import {useLocation, useNavigate, useParams} from "react-router";
import {ScrumlrLogo} from "components/ScrumlrLogo";
import {API} from "api";
import {useAppDispatch} from "store";
import {permittedBoardAccess} from "store/features/board";
import {Button} from "components/Button";
import StanLight from "assets/stan/Stan_Toilette_Light.svg?react";
import StanDark from "assets/stan/Stan_Toilette_Dark.svg?react";
import BackgroundFreeFormLight from "assets/pages/404/404_Background_light.svg?react";
import BackgroundFreeFormDark from "assets/pages/404/404_Background_dark.svg?react";
import BackgroundDetails from "assets/pages/404/Details.svg?react";
import "./RejectionPage.scss";

type RejectionPageProps = {
  status: "rejected" | "too_many_join_requests" | "banned" | "anonymous_join_disabled";
};
// retry interval for banned users in milliseconds
const BANNED_RETRY_INTERVAL_MS = 30_000;

export const RejectionPage = ({status}: RejectionPageProps) => {
  const {t} = useTranslation();
  const dispatch = useAppDispatch();
  const {boardId} = useParams<"boardId">();
  const [isRetrying, setIsRetrying] = useState(false);
  const intervalRef = useRef<ReturnType<typeof setInterval> | null>(null);

  const navigate = useNavigate();
  const location = useLocation();

  const isBanned = status === "banned";
  const isAnonymousJoinDisabled = status === "anonymous_join_disabled";

  const describeRejection = () => {
    if (isBanned) return t("RejectionPage.banned");
    if (isAnonymousJoinDisabled) return t("RejectionPage.anonymousJoinDisabled");
    return t("RejectionPage.description");
  };

  // signing in with an account brings the user back to this board afterwards
  const signIn = () => navigate("/login", {state: {from: {pathname: location.pathname}}});

  // probes the join endpoint without putting the redux store into "pending"
  // so the rejection page (and its retry button) stays mounted when the attempt fails.
  const probeRejoin = useCallback(async () => {
    if (!boardId) return;
    try {
      const result = await API.joinBoard(boardId);
      if (result.status === "ACCEPTED") {
        dispatch(permittedBoardAccess(boardId));
      }
    } catch {
      // network/temporary error: stay on the page and let the next tick try again.
    }
  }, [boardId, dispatch]);

  const tryRejoin = async () => {
    setIsRetrying(true);
    try {
      await probeRejoin();
    } finally {
      // give the user some visual feedback before re-enabling the button
      setTimeout(() => setIsRetrying(false), 1000);
    }
  };

  // automatically poll for unban while banned
  useEffect(() => {
    if (!isBanned || !boardId) return undefined;

    intervalRef.current = setInterval(probeRejoin, BANNED_RETRY_INTERVAL_MS);

    return () => {
      if (intervalRef.current) {
        clearInterval(intervalRef.current);
      }
    };
  }, [isBanned, boardId, probeRejoin]);

  return (
    <div className="rejection-page__root">
      <div className="rejection-page__background">
        <BackgroundFreeFormLight className="rejection-page__background-form rejection-page__background-form--light" />
        <BackgroundFreeFormDark className="rejection-page__background-form rejection-page__background-form--dark" />
        <BackgroundDetails className="rejection-page__background-details" />
      </div>
      <header className="rejection-page__header">
        <div className="rejection-page__logo-container">
          <ScrumlrLogo className="rejection-page__scrumlr-logo" />
        </div>
      </header>
      <main className="rejection-page__main">
        <div className="rejection-page__content">
          <div className="rejection-page__title">{t("RejectionPage.title")}</div>
          <div className="rejection-page__description">{describeRejection()}</div>
          {isBanned && <div className="rejection-page__hint">{t("RejectionPage.bannedRetryHint", {interval: BANNED_RETRY_INTERVAL_MS / 1000})}</div>}
          <div className="rejection-page__button-group">
            {isBanned && (
              <Button className="rejection-board__retry" onClick={tryRejoin} disabled={isRetrying} testId="rejection-board__retry" color="backlog-blue">
                {isRetrying ? t("RejectionPage.retrying") : t("RejectionPage.retry")}
              </Button>
            )}
            {isAnonymousJoinDisabled && (
              <Button className="rejection-board__sign-in" onClick={signIn} testId="rejection-board__sign-in" color="backlog-blue">
                {t("RejectionPage.signIn")}
              </Button>
            )}
            <Button
              className="rejection-board__to-homepage"
              onClick={() => {
                window.location.pathname = "/";
              }}
              testId="rejection-board__to-homepage"
            >
              {t("RejectionPage.button")}
            </Button>
          </div>
        </div>
        <div className="rejection-page__image-wrapper">
          <StanLight className="rejection-page__logo-stan rejection-page__logo-stan--light" />
          <StanDark className="rejection-page__logo-stan rejection-page__logo-stan--dark" />
        </div>
      </main>
    </div>
  );
};
