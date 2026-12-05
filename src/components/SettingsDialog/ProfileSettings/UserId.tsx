import {useTranslation} from "react-i18next";
import {DuplicateIcon} from "components/Icon";
import {TextInput} from "components/TextInput";
import {TextInputAction} from "components/TextInputAction";
import {TextInputLabel} from "components/TextInputLabel";

/**
 * Shows the own user id, e.g. to hand it to the operator with a request to export or delete the own data,
 * or to an administrator who grants rights on the server.
 */
export const UserId = ({id}: {id: string}) => {
  const {t} = useTranslation();

  return (
    <div className="profile-settings__user-id">
      <TextInputLabel label={t("ProfileSettings.userId")} htmlFor="profile-settings__user-id" />
      <TextInput
        id="profile-settings__user-id"
        value={id}
        readOnly
        aria-describedby="profile-settings__data-request-hint profile-settings__user-id-hint"
        actions={
          <TextInputAction title={t("ProfileSettings.copyUserId")} onClick={() => navigator.clipboard.writeText(id)}>
            <DuplicateIcon />
          </TextInputAction>
        }
      />
      <p id="profile-settings__data-request-hint" className="profile-settings__user-id-hint">
        {t("ProfileSettings.dataRequestHint")}
      </p>
      <p id="profile-settings__user-id-hint" className="profile-settings__user-id-hint">
        {t("ProfileSettings.userIdHint")} <code>scrumlr admin grant {id}</code>
      </p>
    </div>
  );
};
