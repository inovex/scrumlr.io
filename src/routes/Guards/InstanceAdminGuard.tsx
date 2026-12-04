import {PropsWithChildren} from "react";
import {useAppSelector} from "store";
import {NotFound} from "routes/NotFound";

/**
 * Renders its children only for signed in (non-anonymous) instance administrators.
 * Everybody else sees the regular not-found page, so the existence of the protected page is not revealed.
 */
export const InstanceAdminGuard = ({children}: PropsWithChildren) => {
  const isInstanceAdmin = useAppSelector((state) => {
    const user = state.auth.user;
    return !!user && !user.isAnonymous && user.instanceRole === "ADMIN";
  });

  return isInstanceAdmin ? <>{children}</> : <NotFound />;
};
