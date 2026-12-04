import {ReactNode, useEffect, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import {useNavigate} from "react-router";
import {isEqual} from "underscore";
import {useAppDispatch, useAppSelector} from "store";
import {deleteInstanceTemplate, Template} from "store/features/templates";
import {isTranslatedTemplateText, translateTemplateText} from "store/features/templates/translation";
import {Button} from "components/Button";
import {ConfirmationDialog} from "components/ConfirmationDialog";
import {PlusIcon, TrashIcon, WarningIcon} from "components/Icon";
import {AdminSection} from "../../components/AdminSection";
import {AdminCard} from "../../components/AdminCard";
import {AdminStatusBadge} from "../../components/AdminStatusBadge";
import {useAdminAnnounce} from "../../components/AdminLiveRegion";
import {focusOnceDialogClosed} from "../../components/focusOnceDialogClosed";
import {ADMIN_ACCENT_COLOR, ADMIN_BASE_PATH, ADMIN_SECTIONS} from "../../sections";

export const INSTANCE_TEMPLATES_PATH = `${ADMIN_BASE_PATH}/${ADMIN_SECTIONS.Templates.path}`;
const NEW_TEMPLATE_PATH = `${INSTANCE_TEMPLATES_PATH}/new`;

// id of the page heading, see AdminSection
const PAGE_HEADING_ID = `admin-section-${ADMIN_SECTIONS.Templates.key}`;
const deleteButtonId = (template: Template) => `admin-template-delete-${template.id}`;

// labels are escaped by React
const UNESCAPED = {interpolation: {escapeValue: false}};

type TemplateRowsProps = {
  templates: Template[];
  columnCounts: Record<string, number>;
};

/** The templates as rows of a table with visible actions; deleting is confirmed and announced in the live region of the page. */
const TemplateRows = ({templates, columnCounts}: TemplateRowsProps) => {
  const {t, i18n} = useTranslation();
  const dispatch = useAppDispatch();
  const navigate = useNavigate();
  const announce = useAdminAnnounce();
  const tableRef = useRef<HTMLTableElement>(null);

  const [templateToDelete, setTemplateToDelete] = useState<Template | null>(null);
  // name of the template that couldn't be deleted
  const [deleteFailedFor, setDeleteFailedFor] = useState<string | null>(null);

  // the dialog locks the focus while it is open, so the focus is moved once it is closed
  const [focusAfterDialog, setFocusAfterDialog] = useState<string | null>(null);
  useEffect(() => {
    if (templateToDelete || !focusAfterDialog) return;
    focusOnceDialogClosed(() => document.getElementById(focusAfterDialog));
    setFocusAfterDialog(null);
  }, [templateToDelete, focusAfterDialog]);

  const cancelDelete = (template: Template) => {
    setTemplateToDelete(null);
    setFocusAfterDialog(deleteButtonId(template));
  };

  const deleteTemplate = (template: Template) => {
    const name = translateTemplateText(template.name, i18n);
    const remaining = templates.length - 1;
    setTemplateToDelete(null);
    setDeleteFailedFor(null);
    dispatch(deleteInstanceTemplate(template.id))
      .unwrap()
      .then(() => {
        announce(t("Admin.Templates.deleted", {name, ...UNESCAPED}));
        // the row and its button are gone: continue with the list, or with the page if it is empty now
        focusOnceDialogClosed(() => (remaining > 0 ? tableRef.current : document.getElementById(PAGE_HEADING_ID)));
      })
      .catch(() => {
        setDeleteFailedFor(name);
        announce(t("Admin.Status.failed", {label: name, error: t("Admin.Templates.deleteError"), ...UNESCAPED}));
        focusOnceDialogClosed(() => document.getElementById(deleteButtonId(template)));
      });
  };

  if (templates.length === 0) {
    return (
      <AdminCard>
        <div className="instance-templates__empty">
          <p>{t("Admin.Templates.empty")}</p>
          <Button color={ADMIN_ACCENT_COLOR} icon={<PlusIcon />} iconPosition="left" onClick={() => navigate(NEW_TEMPLATE_PATH)}>
            {t("Admin.Templates.new")}
          </Button>
        </div>
      </AdminCard>
    );
  }

  return (
    <>
      {deleteFailedFor && (
        <p className="instance-templates__error">
          <WarningIcon className="instance-templates__error-icon" aria-hidden />
          {t("Admin.Templates.deleteFailed", {name: deleteFailedFor, ...UNESCAPED})}
        </p>
      )}
      <AdminCard>
        <table className="instance-templates__table" aria-labelledby={PAGE_HEADING_ID} tabIndex={-1} ref={tableRef}>
          <thead>
            <tr>
              <th scope="col">{t("Admin.Templates.nameColumn")}</th>
              <th scope="col">{t("Admin.Templates.columnsColumn")}</th>
              <th scope="col">
                <span className="admin-visually-hidden">{t("Admin.Templates.actionsColumn")}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {templates.map((template) => {
              const name = translateTemplateText(template.name, i18n);
              return (
                <tr key={template.id}>
                  <td>
                    <div className="instance-templates__name-cell">
                      <span className="instance-templates__name">{name}</span>
                      {isTranslatedTemplateText(template.name, i18n) && <AdminStatusBadge>{t("Admin.Templates.translatedAutomatically")}</AdminStatusBadge>}
                    </div>
                  </td>
                  <td className="instance-templates__columns">{t("Admin.Templates.columns", {count: columnCounts[template.id] ?? 0})}</td>
                  <td>
                    <div className="instance-templates__actions">
                      <button
                        type="button"
                        className="instance-templates__action"
                        aria-label={t("Admin.Templates.edit", {name, ...UNESCAPED})}
                        onClick={() => navigate(`${INSTANCE_TEMPLATES_PATH}/${template.id}`)}
                      >
                        {t("Admin.Templates.editAction")}
                      </button>
                      <button
                        id={deleteButtonId(template)}
                        type="button"
                        className="instance-templates__action instance-templates__action--danger"
                        aria-label={t("Admin.Templates.delete", {name, ...UNESCAPED})}
                        onClick={() => setTemplateToDelete(template)}
                      >
                        {t("Admin.Templates.deleteAction")}
                      </button>
                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </AdminCard>
      {templateToDelete && (
        <ConfirmationDialog
          title={t("Admin.Templates.confirmDeleteTitle", {name: translateTemplateText(templateToDelete.name, i18n), ...UNESCAPED})}
          text={t("Admin.Templates.confirmDeleteText")}
          icon={TrashIcon}
          variant="danger"
          onAccept={() => deleteTemplate(templateToDelete)}
          onAcceptLabel={t("Admin.Templates.deleteAccept")}
          onDecline={() => cancelDelete(templateToDelete)}
          onDeclineLabel={t("ConfirmationDialog.cancel")}
        />
      )}
    </>
  );
};

type InstanceTemplateListProps = {
  // shown instead of the list while the templates are not loaded
  loadState?: ReactNode;
};

/**
 * Templates section with the list of the instance templates and actions to create, edit and delete them.
 * "New template" is offered in the page header, or as the only action of the empty state.
 */
export const InstanceTemplateList = ({loadState}: InstanceTemplateListProps) => {
  const {t} = useTranslation();
  const navigate = useNavigate();

  const templates = useAppSelector((state) => state.templates.filter((template) => template.type === "RECOMMENDED"), isEqual);
  const columnCounts = useAppSelector(
    (state) => Object.fromEntries(templates.map((template) => [template.id, state.templateColumns.filter((column) => column.template === template.id).length])),
    isEqual
  );

  const newTemplate =
    !loadState && templates.length > 0 ? (
      <Button color={ADMIN_ACCENT_COLOR} icon={<PlusIcon />} iconPosition="left" onClick={() => navigate(NEW_TEMPLATE_PATH)}>
        {t("Admin.Templates.new")}
      </Button>
    ) : undefined;

  return (
    <AdminSection section="Templates" actions={newTemplate}>
      {loadState ?? <TemplateRows templates={templates} columnCounts={columnCounts} />}
    </AdminSection>
  );
};
