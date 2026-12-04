import {useState} from "react";
import {useTranslation} from "react-i18next";
import {useNavigate} from "react-router";
import {isEqual} from "underscore";
import {useAppDispatch, useAppSelector} from "store";
import {deleteInstanceTemplate, Template} from "store/features/templates";
import {isTranslatedTemplateText, translateTemplateText} from "store/features/templates/translation";
import {Button} from "components/Button";
import {ConfirmationDialog} from "components/ConfirmationDialog";
import {EditIcon, PlusIcon, TrashIcon} from "components/Icon";
import {Toast} from "utils/Toast";
import {ADMIN_ACCENT_COLOR, ADMIN_BASE_PATH, ADMIN_SECTIONS} from "../../sections";

export const INSTANCE_TEMPLATES_PATH = `${ADMIN_BASE_PATH}/${ADMIN_SECTIONS.Templates.path}`;

/** List of the instance templates with actions to create, edit and delete them (content of the Templates section). */
export const InstanceTemplateList = () => {
  const {t, i18n} = useTranslation();
  const dispatch = useAppDispatch();
  const navigate = useNavigate();

  const templates = useAppSelector((state) => state.templates.filter((template) => template.type === "RECOMMENDED"), isEqual);
  const columnCounts = useAppSelector(
    (state) => Object.fromEntries(templates.map((template) => [template.id, state.templateColumns.filter((column) => column.template === template.id).length])),
    isEqual
  );

  const [templateToDelete, setTemplateToDelete] = useState<Template | null>(null);

  const deleteTemplate = (template: Template) => {
    setTemplateToDelete(null);
    dispatch(deleteInstanceTemplate(template.id))
      .unwrap()
      .catch(() => Toast.error({title: t("Admin.Templates.deleteError")}));
  };

  return (
    <>
      <div className="instance-templates__actions">
        <Button color={ADMIN_ACCENT_COLOR} icon={<PlusIcon />} iconPosition="left" onClick={() => navigate(`${INSTANCE_TEMPLATES_PATH}/new`)}>
          {t("Admin.Templates.new")}
        </Button>
      </div>
      {templates.length === 0 ? (
        <p className="admin-section__hint">{t("Admin.Templates.empty")}</p>
      ) : (
        <ul className="settings-dialog__group instance-templates__list">
          {templates.map((template) => {
            const name = translateTemplateText(template.name, i18n);
            return (
              <li key={template.id} className="instance-templates__item">
                <div className="instance-templates__item-text">
                  <span className="instance-templates__item-name">{name}</span>
                  <span className="instance-templates__item-details">
                    {t("Admin.Templates.columns", {count: columnCounts[template.id] ?? 0})}
                    {isTranslatedTemplateText(template.name, i18n) && <span className="instance-templates__badge">{t("Admin.Templates.translatedAutomatically")}</span>}
                  </span>
                </div>
                <button
                  type="button"
                  className="instance-templates__icon-button"
                  aria-label={t("Admin.Templates.edit", {name})}
                  title={t("Admin.Templates.edit", {name})}
                  onClick={() => navigate(`${INSTANCE_TEMPLATES_PATH}/${template.id}`)}
                >
                  <EditIcon aria-hidden />
                </button>
                <button
                  type="button"
                  className="instance-templates__icon-button"
                  aria-label={t("Admin.Templates.delete", {name})}
                  title={t("Admin.Templates.delete", {name})}
                  onClick={() => setTemplateToDelete(template)}
                >
                  <TrashIcon aria-hidden />
                </button>
              </li>
            );
          })}
        </ul>
      )}
      {templateToDelete && (
        <ConfirmationDialog
          title={t("Admin.Templates.confirmDelete")}
          onAccept={() => deleteTemplate(templateToDelete)}
          onDecline={() => setTemplateToDelete(null)}
          icon={TrashIcon}
          warning
        />
      )}
    </>
  );
};
