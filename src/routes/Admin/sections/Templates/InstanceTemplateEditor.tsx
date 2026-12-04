import {useState} from "react";
import {useTranslation} from "react-i18next";
import {Link, useNavigate, useParams} from "react-router";
import {isEqual} from "underscore";
import {useAppDispatch, useAppSelector} from "store";
import {createInstanceTemplate, updateInstanceTemplate} from "store/features/templates";
import {isTranslatedTemplateText, translateTemplateText} from "store/features/templates/translation";
import {EditableTemplateColumn} from "store/features/templateColumns";
import {InstanceTemplateRequest} from "store/features/instanceSettings/types";
import {DEFAULT_TEMPLATE} from "constants/templates";
import {InfoIcon, PlusIcon, WarningIcon} from "components/Icon";
import {EditorShell, EditorSubmitPayload} from "routes/Boards/Editor/EditorShell";
import {AdminPageHeader} from "../../components/AdminPageHeader";
import {INSTANCE_TEMPLATES_PATH} from "./InstanceTemplateList";

const NEW_TEMPLATE_EDITOR_ID = "new-instance-template";

// the server replaces template and columns completely, so all remaining columns are sent
const toRequest = ({name, description, columns}: EditorSubmitPayload): InstanceTemplateRequest => ({
  template: {name, description},
  columns: columns.map(({name: columnName, description: columnDescription, color, visible, index}) => ({name: columnName, description: columnDescription, color, visible, index})),
});

/**
 * Creates (`/admin/templates/new`) or edits (`/admin/templates/:id`) an instance template with the editor of the templates page.
 * Seeded templates are opened with their translated texts; saving stores these texts, so they are no longer translated.
 */
export const InstanceTemplateEditor = () => {
  const {t, i18n} = useTranslation();
  const dispatch = useAppDispatch();
  const navigate = useNavigate();
  const {id} = useParams();

  const template = useAppSelector((state) => (id ? state.templates.find((candidate) => candidate.id === id && candidate.type === "RECOMMENDED") : undefined));
  const columns = useAppSelector((state) => (id ? state.templateColumns.filter((column) => column.template === id).toSorted((a, b) => a.index - b.index) : []), isEqual);

  const [saveFailed, setSaveFailed] = useState(false);

  const backToList = () => navigate(INSTANCE_TEMPLATES_PATH);

  const save = (payload: EditorSubmitPayload) => {
    const body = toRequest(payload);
    setSaveFailed(false);
    const request = id ? dispatch(updateInstanceTemplate({id, body})) : dispatch(createInstanceTemplate(body));
    request
      .unwrap()
      .then(backToList)
      .catch(() => setSaveFailed(true));
  };

  const title = t(id ? "Admin.Templates.editTitle" : "Admin.Templates.createTitle");

  const renderEditor = () => {
    if (id && !template) {
      return (
        <p className="admin-section__hint">
          {t("Admin.Templates.notFound")} <Link to={INSTANCE_TEMPLATES_PATH}>{t("Admin.Templates.title")}</Link>
        </p>
      );
    }

    const initialColumns: EditableTemplateColumn[] = template
      ? columns.map((column) => ({
          ...column,
          name: translateTemplateText(column.name, i18n),
          description: translateTemplateText(column.description, i18n),
          persisted: true,
          mode: undefined,
        }))
      : DEFAULT_TEMPLATE.columns.map((column) => ({...column, template: NEW_TEMPLATE_EDITOR_ID, persisted: false, mode: "create"}));

    // texts of seeded templates are translated automatically until they are edited here
    const isSeeded =
      !!template && [template.name, template.description, ...columns.flatMap((column) => [column.name, column.description])].some((text) => isTranslatedTemplateText(text, i18n));

    return (
      <>
        {isSeeded && (
          <p className="admin-section__info">
            <InfoIcon aria-hidden />
            {t("Admin.Templates.notTranslatedAfterEditing")}
          </p>
        )}
        {saveFailed && (
          <p className="instance-templates__error" role="alert">
            <WarningIcon className="instance-templates__error-icon" aria-hidden />
            {t("Admin.Templates.saveError")}
          </p>
        )}
        <EditorShell
          editorId={template?.id ?? NEW_TEMPLATE_EDITOR_ID}
          initialName={template ? translateTemplateText(template.name, i18n) : ""}
          initialDescription={template ? translateTemplateText(template.description, i18n) : ""}
          initialColumns={initialColumns}
          submitLabel={t(id ? "Templates.TemplateEditor.saveEdit" : "Templates.TemplateEditor.saveCreate")}
          submitIcon={<PlusIcon />}
          onSubmit={save}
          onCancel={backToList}
        />
      </>
    );
  };

  return (
    <section className="instance-template-editor" aria-labelledby="admin-instance-template-editor-title">
      <AdminPageHeader title={title} titleId="admin-instance-template-editor-title" />
      {renderEditor()}
    </section>
  );
};
