import {useEffect} from "react";
import classNames from "classnames";
import {Navigate, Route, Routes} from "react-router";
import {useStore} from "react-redux";
import {ApplicationState, useAppDispatch} from "store";
import {fetchAuthProviders} from "store/features/instanceSettings";
import {getColorClassName} from "constants/colors";
import {Access} from "./sections/Access/Access";
import {Providers} from "./sections/Providers/Providers";
import {AddProvider} from "./sections/Providers/AddProvider";
import {ADD_PROVIDER_SUB_PATH} from "./sections/Providers/providerDisplay";
import {BoardDefaults} from "./sections/BoardDefaults/BoardDefaults";
import {InstanceTemplates} from "./sections/Templates/InstanceTemplates";
import {Administrators} from "./sections/Administrators/Administrators";
import {AuditLog} from "./sections/AuditLog/AuditLog";
import {UsersData} from "./sections/UsersData/UsersData";
import {AdminTopBar} from "./components/AdminTopBar";
import {AdminNavigation} from "./components/AdminNavigation";
import {ADMIN_ACCENT_COLOR, ADMIN_SECTIONS, adminSectionPath} from "./sections";
import "./Admin.scss";

const DEFAULT_SECTION_PATH = adminSectionPath(ADMIN_SECTIONS.Providers);

/**
 * Administration page of the instance (`/admin/*`): top bar, grouped navigation and the current section.
 * Access is checked by the surrounding route guards.
 */
export const Admin = () => {
  const dispatch = useAppDispatch();
  const store = useStore<ApplicationState>();

  // the navigation warns about providers that don't work, in every section; the providers section loads them itself
  useEffect(() => {
    if (store.getState().instanceSettings.providers.status === "idle") {
      dispatch(fetchAuthProviders());
    }
  }, [dispatch, store]);

  return (
    <div className={classNames("admin", getColorClassName(ADMIN_ACCENT_COLOR))}>
      <AdminTopBar />
      <div className="admin__body">
        <aside className="admin__sidebar">
          <AdminNavigation />
        </aside>
        <main className="admin__content">
          <Routes>
            <Route path={ADMIN_SECTIONS.Providers.path} element={<Providers />} />
            <Route path={`${ADMIN_SECTIONS.Providers.path}/${ADD_PROVIDER_SUB_PATH}`} element={<AddProvider />} />
            <Route path={ADMIN_SECTIONS.Access.path} element={<Access />} />
            <Route path={ADMIN_SECTIONS.BoardDefaults.path} element={<BoardDefaults />} />
            {/* list and editor of the instance templates */}
            <Route path={`${ADMIN_SECTIONS.Templates.path}/*`} element={<InstanceTemplates />} />
            {/* list of the administrators and the page to add one */}
            <Route path={`${ADMIN_SECTIONS.Administrators.path}/*`} element={<Administrators />} />
            {/* search for people, the page of a person and the page to delete them */}
            <Route path={`${ADMIN_SECTIONS.UsersData.path}/*`} element={<UsersData />} />
            {/* list of the audit log and the page of one entry */}
            <Route path={`${ADMIN_SECTIONS.AuditLog.path}/*`} element={<AuditLog />} />
            <Route path="*" element={<Navigate to={DEFAULT_SECTION_PATH} replace />} />
          </Routes>
        </main>
      </div>
    </div>
  );
};
