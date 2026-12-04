import {createReducer} from "@reduxjs/toolkit";
import {InstanceSettingKey, InstanceSettingsState, UNKNOWN_ERROR_CODE} from "./types";
import {
  createAuthProvider,
  deleteAuthProvider,
  fetchAuthProviders,
  fetchInstanceSettings,
  saveInstanceSettings,
  setAuthProviderEnabled,
  testAuthProviderDiscovery,
  updateInstanceSetting,
} from "./thunks";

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

export const instanceSettingsReducer = createReducer(initialInstanceSettingsState, (builder) =>
  builder
    // settings
    .addCase(fetchInstanceSettings.pending, (state) => {
      state.status = "loading";
      state.errorCode = undefined;
    })
    .addCase(fetchInstanceSettings.fulfilled, (state, action) => {
      state.status = "loaded";
      state.settings = action.payload.settings;
    })
    .addCase(fetchInstanceSettings.rejected, (state, action) => {
      state.status = "error";
      state.errorCode = action.payload ?? UNKNOWN_ERROR_CODE;
    })
    .addCase(updateInstanceSetting.pending, (state, action) => {
      const {key} = action.meta.arg;
      state.pending[key] = true;
      delete state.errors[key];
    })
    .addCase(updateInstanceSetting.fulfilled, (state, action) => {
      const {key} = action.meta.arg;
      // only take over the changed key: responses of parallel updates may contain outdated values of other keys
      state.settings[key] = action.payload.settings[key];
      delete state.pending[key];
    })
    .addCase(updateInstanceSetting.rejected, (state, action) => {
      const {key} = action.meta.arg;
      delete state.pending[key];
      state.errors[key] = action.payload ?? UNKNOWN_ERROR_CODE;
    })
    .addCase(saveInstanceSettings.fulfilled, (state, action) => {
      // only take over the saved keys: responses of parallel updates may contain outdated values of other keys
      (Object.keys(action.meta.arg) as InstanceSettingKey[]).forEach((key) => {
        state.settings[key] = action.payload.settings[key];
      });
    })
    // auth providers
    .addCase(fetchAuthProviders.pending, (state) => {
      state.providers.status = "loading";
      state.providers.errorCode = undefined;
    })
    .addCase(fetchAuthProviders.fulfilled, (state, action) => {
      state.providers.status = "loaded";
      state.providers.customProvidersAvailable = action.payload.customProvidersAvailable;
      state.providers.redirectUriBase = action.payload.redirectUriBase;
      state.providers.items = action.payload.providers;
    })
    .addCase(fetchAuthProviders.rejected, (state, action) => {
      state.providers.status = "error";
      state.providers.errorCode = action.payload ?? UNKNOWN_ERROR_CODE;
    })
    .addCase(setAuthProviderEnabled.pending, (state, action) => {
      const {id} = action.meta.arg;
      state.providers.pending[id] = true;
      delete state.providers.errors[id];
    })
    .addCase(setAuthProviderEnabled.fulfilled, (state, action) => {
      const {id} = action.meta.arg;
      state.providers.items = state.providers.items.map((provider) => (provider.id === id ? action.payload : provider));
      delete state.providers.pending[id];
    })
    .addCase(setAuthProviderEnabled.rejected, (state, action) => {
      const {id} = action.meta.arg;
      delete state.providers.pending[id];
      state.providers.errors[id] = action.payload ?? UNKNOWN_ERROR_CODE;
    })
    .addCase(createAuthProvider.pending, (state) => {
      state.providers.create = {pending: true};
    })
    .addCase(createAuthProvider.fulfilled, (state, action) => {
      state.providers.items.push(action.payload);
      state.providers.create = {pending: false};
    })
    .addCase(createAuthProvider.rejected, (state, action) => {
      state.providers.create = {pending: false, errorCode: action.payload ?? UNKNOWN_ERROR_CODE};
    })
    .addCase(deleteAuthProvider.pending, (state, action) => {
      const id = action.meta.arg;
      state.providers.pending[id] = true;
      delete state.providers.errors[id];
    })
    .addCase(deleteAuthProvider.fulfilled, (state, action) => {
      const id = action.meta.arg;
      state.providers.items = state.providers.items.filter((provider) => provider.id !== id);
      delete state.providers.pending[id];
    })
    .addCase(deleteAuthProvider.rejected, (state, action) => {
      const id = action.meta.arg;
      delete state.providers.pending[id];
      state.providers.errors[id] = action.payload ?? UNKNOWN_ERROR_CODE;
    })
    .addCase(testAuthProviderDiscovery.pending, (state) => {
      state.providers.discovery = {pending: true};
    })
    .addCase(testAuthProviderDiscovery.fulfilled, (state, action) => {
      state.providers.discovery = {pending: false, result: action.payload};
    })
    .addCase(testAuthProviderDiscovery.rejected, (state, action) => {
      state.providers.discovery = {pending: false, errorCode: action.payload ?? UNKNOWN_ERROR_CODE};
    })
);
