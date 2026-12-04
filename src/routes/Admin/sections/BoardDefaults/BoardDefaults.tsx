import {useEffect} from "react";
import {useTranslation} from "react-i18next";
import {useAppDispatch, useAppSelector} from "store";
import {AccessPolicy} from "store/features/board/types";
import {fetchInstanceSettings, InstanceSettingKey, InstanceSettings, updateInstanceSetting} from "store/features/instanceSettings";
import {TranslationKey} from "utils/i18n";
import {AdminSection} from "../../components/AdminSection";
import {AdminCard} from "../../components/AdminCard";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {AdminSettingRow} from "../../components/AdminSettingRow";
import {ACCESS_POLICIES, AccessPolicies, AccessPoliciesForm} from "./AccessPoliciesForm";
import "./BoardDefaults.scss";

// defaults applied to new boards; the labels are the ones of the board settings
const BOARD_FLAGS: {key: InstanceSettingKey; labelKey: TranslationKey}[] = [
  {key: "boardDefaultShowAuthors", labelKey: "BoardSettings.ShowAuthorOption"},
  {key: "boardDefaultShowNotesOfOtherUsers", labelKey: "BoardSettings.ShowOtherUsersNotesOption"},
  {key: "boardDefaultShowNoteReactions", labelKey: "BoardSettings.ShowNoteReactionsOptions"},
  {key: "boardDefaultAllowStacking", labelKey: "BoardSettings.AllowNoteRepositioningOption"},
];

const NEW_BOARDS_TITLE_ID = "admin-board-defaults-new-boards";

const isAccessPolicy = (value: unknown): value is AccessPolicy => ACCESS_POLICIES.some(({policy}) => policy === value);

const savedPolicies = (settings: InstanceSettings): AccessPolicies => ({
  defaultPolicy: isAccessPolicy(settings.boardDefaultAccessPolicy) ? settings.boardDefaultAccessPolicy : undefined,
  allowed: (Array.isArray(settings.allowedAccessPolicies) ? settings.allowedAccessPolicies : []).filter(isAccessPolicy),
});

/**
 * Board defaults of the instance, in two cards with different ways of saving:
 * the access policies are saved explicitly (they depend on each other), the settings of new boards immediately.
 */
export const BoardDefaults = () => {
  const {t} = useTranslation();
  const dispatch = useAppDispatch();
  const {status, settings, pending, errors} = useAppSelector((state) => state.instanceSettings);

  useEffect(() => {
    if (status === "idle") {
      dispatch(fetchInstanceSettings());
    }
  }, [dispatch, status]);

  const renderContent = () => {
    if (status === "error") {
      return <AdminLoadError onRetry={() => dispatch(fetchInstanceSettings())} />;
    }
    if (status !== "loaded") {
      return <AdminLoading />;
    }

    return (
      <>
        <AccessPoliciesForm saved={savedPolicies(settings)} />
        <div role="group" aria-labelledby={NEW_BOARDS_TITLE_ID}>
          <AdminCard title={<span id={NEW_BOARDS_TITLE_ID}>{t("Admin.BoardDefaults.newBoards")}</span>}>
            {BOARD_FLAGS.map(({key, labelKey}) => {
              const errorCode = errors[key];
              return (
                <AdminSettingRow
                  key={key}
                  id={`admin-board-defaults-${key}`}
                  label={t(labelKey)}
                  checked={settings[key] === true}
                  pending={!!pending[key]}
                  error={errorCode ? t("Admin.Error.save") : undefined}
                  onToggle={(value) => dispatch(updateInstanceSetting({key, value}))}
                />
              );
            })}
          </AdminCard>
        </div>
      </>
    );
  };

  return <AdminSection section="BoardDefaults">{renderContent()}</AdminSection>;
};
