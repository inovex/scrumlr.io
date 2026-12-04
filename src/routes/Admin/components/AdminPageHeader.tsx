import {ReactElement, ReactNode} from "react";

export type AdminPageHeaderProps = {
  title: string;
  description?: string;
  // e.g. the primary action of the page
  actions?: ReactNode;
};

export const AdminPageHeader = (_props: AdminPageHeaderProps): ReactElement => {
  throw new Error("not implemented");
};
