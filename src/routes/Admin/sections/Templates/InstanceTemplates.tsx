import {useCallback, useEffect, useState} from "react";
import {Route, Routes} from "react-router";
import {useAppDispatch} from "store";
import {getInstanceTemplates} from "store/features/templates";
import {AdminSection} from "../../components/AdminSection";
import {AdminLoadError, AdminLoading} from "../../components/LoadState";
import {InstanceTemplateList} from "./InstanceTemplateList";
import {InstanceTemplateEditor} from "./InstanceTemplateEditor";
import "./InstanceTemplates.scss";

type LoadStatus = "loading" | "loaded" | "error";

/**
 * Templates section of the administration: the instance templates, which everyone sees as recommended templates.
 * They are loaded once for the list and the editor (`/admin/templates`, `/admin/templates/new`, `/admin/templates/:id`),
 * so returning from the editor shows the saved state without loading again.
 */
export const InstanceTemplates = () => {
  const dispatch = useAppDispatch();
  const [status, setStatus] = useState<LoadStatus>("loading");

  const load = useCallback(() => {
    setStatus("loading");
    dispatch(getInstanceTemplates())
      .unwrap()
      .then(() => setStatus("loaded"))
      .catch(() => setStatus("error"));
  }, [dispatch]);

  useEffect(() => {
    load();
  }, [load]);

  const loadState = status === "error" ? <AdminLoadError onRetry={load} /> : <AdminLoading />;
  // the editor needs the loaded template for its initial values
  const editor = status === "loaded" ? <InstanceTemplateEditor /> : <AdminSection section="Templates">{loadState}</AdminSection>;

  return (
    <Routes>
      <Route index element={<AdminSection section="Templates">{status === "loaded" ? <InstanceTemplateList /> : loadState}</AdminSection>} />
      <Route path="new" element={editor} />
      <Route path=":id" element={editor} />
    </Routes>
  );
};
