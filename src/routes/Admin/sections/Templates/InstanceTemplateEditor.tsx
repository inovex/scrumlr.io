import {useEffect, useRef} from "react";
import classNames from "classnames";
import {useTranslation} from "react-i18next";
import {Link, useNavigate, useParams} from "react-router";
import {isEqual} from "underscore";
import {useAppDispatch, useAppSelector} from "store";
import {createInstanceTemplate, updateInstanceTemplate} from "store/features/templates";
import {isTranslatedTemplateText, translateTemplateText} from "store/features/templates/translation";
import {EditableTemplateColumn} from "store/features/templateColumns";
import {InstanceTemplateRequest} from "store/features/instanceSettings/types";
import {DEFAULT_TEMPLATE} from "constants/templates";
import {getColorClassName} from "constants/colors";
import {InfoIcon, PlusIcon} from "components/Icon";
import {Toast} from "utils/Toast";
import {EditorShell, EditorSubmitPayload} from "routes/Boards/Editor/EditorShell";
import {ADMIN_SECTIONS} from "../../sections";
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
  const headingRef = useRef<HTMLHeadingElement>(null);

  const template = useAppSelector((state) => (id ? state.templates.find((candidate) => candidate.id === id && candidate.type === "RECOMMENDED") : undefined));
  const columns = useAppSelector((state) => (id ? state.templateColumns.filter((column) => column.template === id).toSorted((a, b) => a.index - b.index) : []), isEqual);

  useEffect(() => {
    headingRef.current?.focus();
  }, []);

  const backToList = () => navigate(INSTANCE_TEMPLATES_PATH);

  const save = (payload: EditorSubmitPayload) => {
    const body = toRequest(payload);
    const request = id ? dispatch(updateInstanceTemplate({id, body})) : dispatch(createInstanceTemplate(body));
    request
      .unwrap()
      .then(backToList)
      .catch(() => Toast.error({title: t("Admin.Templates.saveError")}));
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
    <section
      className={classNames("settings-dialog__container", "instance-template-editor", getColorClassName(ADMIN_SECTIONS.Templates.color))}
      aria-labelledby="admin-instance-template-editor-title"
    >
      <header className="settings-dialog__header">
        <h2 id="admin-instance-template-editor-title" className="settings-dialog__header-text admin-section__title" tabIndex={-1} ref={headingRef}>
          {title}
        </h2>
      </header>
      {renderEditor()}
    </section>
  );
};
