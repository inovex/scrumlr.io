import {Navigate, Route, Routes} from "react-router";
import {AdminLiveRegionProvider} from "../../components/AdminLiveRegion";
import {UsersSearch} from "./UsersSearch";
import {UserDetail} from "./UserDetail";
import {DeleteUser} from "./DeleteUser";
import {USERS_DATA_PATH} from "./usersDataModel";
import "./UsersData.scss";

/**
 * Section "Users & data" to answer access and deletion requests: the search for people (`/admin/users`),
 * the page of a person with export (`/admin/users/:id`) and the page to delete them (`/admin/users/:id/delete`).
 * All pages share the one live region of the section.
 */
export const UsersData = () => (
  <AdminLiveRegionProvider>
    <Routes>
      <Route index element={<UsersSearch />} />
      <Route path=":id" element={<UserDetail />} />
      <Route path=":id/delete" element={<DeleteUser />} />
      <Route path="*" element={<Navigate to={USERS_DATA_PATH} replace />} />
    </Routes>
  </AdminLiveRegionProvider>
);
