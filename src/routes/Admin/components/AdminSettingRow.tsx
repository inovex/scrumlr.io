import {ReactElement} from "react";

export type AdminSettingRowProps = {
  id: string;
  label: string;
  description?: string;
  // value confirmed by the server
  checked: boolean;
  // a change is being saved
  pending: boolean;
  // translated message of the last failed save
  error?: string;
  // the value can't be changed here at the moment; the switch stays focusable and explains why
  lockedReason?: string;
  onToggle: (value: boolean) => void;
};

export const AdminSettingRow = (_props: AdminSettingRowProps): ReactElement => {
  throw new Error("not implemented");
};
