import {PropsWithChildren} from "react";
import {useAppSelector} from "store";
import {isInstanceAdmin} from "store/features/auth/selectors";
import {NotFound} from "routes/NotFound";

/**
 * Renders its children only for signed in (non-anonymous) instance administrators.
 * Everybody else sees the regular not-found page, so the existence of the protected page is not revealed.
 */
export const InstanceAdminGuard = ({children}: PropsWithChildren) => {
  const isAdmin = useAppSelector(isInstanceAdmin);

  return isAdmin ? <>{children}</> : <NotFound />;
};
