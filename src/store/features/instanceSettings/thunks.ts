import {createAsyncThunk} from "@reduxjs/toolkit";
import {AdminProviderDto, AdminProvidersDto, AdminSettingsDto, CreateAuthProviderRequest, DiscoveryTestResult, InstanceSettingKey, InstanceSettingValue} from "./types";

// all thunks reject with the error code (`rejectWithValue(code)`), UNKNOWN_ERROR_CODE if the server sent none
type RejectWithCode = {rejectValue: string};

export const fetchInstanceSettings = createAsyncThunk<AdminSettingsDto, void, RejectWithCode>("instanceSettings/fetch", async () => {
  throw new Error("not implemented");
});

// pessimistic: the value is only applied after the server confirmed it
export const updateInstanceSetting = createAsyncThunk<AdminSettingsDto, {key: InstanceSettingKey; value: InstanceSettingValue}, RejectWithCode>(
  "instanceSettings/update",
  async () => {
    throw new Error("not implemented");
  }
);

export const fetchAuthProviders = createAsyncThunk<AdminProvidersDto, void, RejectWithCode>("instanceSettings/fetchAuthProviders", async () => {
  throw new Error("not implemented");
});

// pessimistic: the provider is only updated after the server confirmed it
export const setAuthProviderEnabled = createAsyncThunk<AdminProviderDto, {id: string; enabled: boolean}, RejectWithCode>("instanceSettings/setAuthProviderEnabled", async () => {
  throw new Error("not implemented");
});

export const createAuthProvider = createAsyncThunk<AdminProviderDto, CreateAuthProviderRequest, RejectWithCode>("instanceSettings/createAuthProvider", async () => {
  throw new Error("not implemented");
});

export const deleteAuthProvider = createAsyncThunk<string, string, RejectWithCode>("instanceSettings/deleteAuthProvider", async () => {
  throw new Error("not implemented");
});

export const testAuthProviderDiscovery = createAsyncThunk<DiscoveryTestResult, string, RejectWithCode>("instanceSettings/testAuthProviderDiscovery", async () => {
  throw new Error("not implemented");
});
