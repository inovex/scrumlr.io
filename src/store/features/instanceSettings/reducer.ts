import {createReducer} from "@reduxjs/toolkit";
import {InstanceSettingsState} from "./types";

export const initialInstanceSettingsState: InstanceSettingsState = {
  status: "idle",
  settings: {},
  pending: {},
  errors: {},
  providers: {
    status: "idle",
    customProvidersAvailable: false,
    redirectUriBase: null,
    items: [],
    pending: {},
    errors: {},
    create: {pending: false},
    discovery: {pending: false},
  },
};

export const instanceSettingsReducer = createReducer(initialInstanceSettingsState, () => {});
