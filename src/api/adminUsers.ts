import {AdminUserDetail, DeletionPlan, DeletionReceipt, PageRequest, UserBoardsPage, UserDeletionRequest, UserExport, UserSearchResult} from "types/adminUsers";

const notImplemented = (): never => {
  throw new Error("not implemented");
};

// All functions throw an `ApiError` (see ./apiError) with `status`, the server's `code` and, for 409/410, `currentPlan`/`receipt` on failure.
export const AdminUsersAPI = {
  /** GET /admin/users?query=&accountType= */
  searchUsers: async (_query: string, _accountType?: string): Promise<UserSearchResult> => notImplemented(),

  /** GET /admin/users/{id} */
  getUser: async (_id: string): Promise<AdminUserDetail> => notImplemented(),

  /** GET /admin/users/{id}/boards?cursor=&limit= */
  getUserBoards: async (_id: string, _page?: PageRequest): Promise<UserBoardsPage> => notImplemented(),

  /** GET /admin/users/{id}/export?ticketRef= as file with the name from the server */
  exportUser: async (_id: string, _ticketRef?: string): Promise<UserExport> => notImplemented(),

  /** POST /admin/users/{id}/deletion-preview with mode DELETE */
  getDeletionPreview: async (_id: string): Promise<DeletionPlan> => notImplemented(),

  /** DELETE /admin/users/{id} with mode DELETE */
  deleteUser: async (_id: string, _request: UserDeletionRequest): Promise<DeletionReceipt> => notImplemented(),
};
