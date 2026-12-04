import {Navigate, Route, Routes} from "react-router";
import {AdminLiveRegionProvider} from "../../components/AdminLiveRegion";
import {AdministratorList} from "./AdministratorList";
import {AddAdministrator} from "./AddAdministrator";
import {ADMINISTRATORS_PATH} from "./adminUsers";
import "./Administrators.scss";

/**
 * Administrators section: the list of the instance administrators (`/admin/administrators`)
 * and the page to add one (`/admin/administrators/new`).
 * Both pages share one live region, so the result of adding is still announced after returning to the list.
 */
export const Administrators = () => (
  <AdminLiveRegionProvider>
    <Routes>
      <Route index element={<AdministratorList />} />
      <Route path="new" element={<AddAdministrator />} />
      <Route path="*" element={<Navigate to={ADMINISTRATORS_PATH} replace />} />
    </Routes>
  </AdminLiveRegionProvider>
);
