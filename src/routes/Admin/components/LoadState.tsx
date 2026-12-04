import {useTranslation} from "react-i18next";
import {Button} from "components/Button";
import {LoadingIndicator} from "components/LoadingIndicator";
import "./AdminSection.scss";

export const AdminLoading = () => {
  const {t} = useTranslation();
  return (
    <div className="admin-section__loading" role="status" aria-label={t("Admin.loading")}>
      <LoadingIndicator />
    </div>
  );
};

// message: what could not be loaded; by default the settings
export const AdminLoadError = ({onRetry, message}: {onRetry: () => void; message?: string}) => {
  const {t} = useTranslation();
  return (
    <div className="admin-section__load-error">
      <p>{message ?? t("Admin.Error.load")}</p>
      <Button color="backlog-blue" onClick={onRetry}>
        {t("Admin.Error.retry")}
      </Button>
    </div>
  );
};
