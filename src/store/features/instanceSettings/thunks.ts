import {createAsyncThunk} from "@reduxjs/toolkit";
import {API} from "api";
import {ApiError} from "api/apiError";
import {
  AdminProviderDto,
  AdminProvidersDto,
  AdminSettingsDto,
  CreateAuthProviderRequest,
  DiscoveryTestResult,
  InstanceSettingKey,
  InstanceSettings,
  InstanceSettingValue,
  UNKNOWN_ERROR_CODE,
} from "./types";

// all thunks reject with the error code (`rejectWithValue(code)`), UNKNOWN_ERROR_CODE if the server sent none
type RejectWithCode = {rejectValue: string};

const errorCode = (error: unknown) => (error instanceof ApiError && error.code ? error.code : UNKNOWN_ERROR_CODE);

/**
 * Runs the request and rejects the thunk with the error code on failure.
 */
const withErrorCode = async <T, R>(request: () => Promise<T>, rejectWithValue: (code: string) => R): Promise<T | R> => {
  try {
    return await request();
  } catch (error) {
    return rejectWithValue(errorCode(error));
  }
};

export const fetchInstanceSettings = createAsyncThunk<AdminSettingsDto, void, RejectWithCode>("instanceSettings/fetch", (_payload, {rejectWithValue}) =>
  withErrorCode(() => API.getSettings(), rejectWithValue)
);

// pessimistic: the value is only applied after the server confirmed it
export const updateInstanceSetting = createAsyncThunk<AdminSettingsDto, {key: InstanceSettingKey; value: InstanceSettingValue}, RejectWithCode>(
  "instanceSettings/update",
  ({key, value}, {rejectWithValue}) => withErrorCode(() => API.updateSettings({[key]: value}), rejectWithValue)
);

// pessimistic: saves several settings in one request (e.g. settings that depend on each other); applied after the server confirmed them
export const saveInstanceSettings = createAsyncThunk<AdminSettingsDto, InstanceSettings, RejectWithCode>("instanceSettings/save", (patch, {rejectWithValue}) =>
  withErrorCode(() => API.updateSettings(patch), rejectWithValue)
);

export const fetchAuthProviders = createAsyncThunk<AdminProvidersDto, void, RejectWithCode>("instanceSettings/fetchAuthProviders", (_payload, {rejectWithValue}) =>
  withErrorCode(() => API.getProviders(), rejectWithValue)
);

// pessimistic: the provider is only updated after the server confirmed it
export const setAuthProviderEnabled = createAsyncThunk<AdminProviderDto, {id: string; enabled: boolean}, RejectWithCode>(
  "instanceSettings/setAuthProviderEnabled",
  ({id, enabled}, {rejectWithValue}) => withErrorCode(() => API.setProviderEnabled(id, enabled), rejectWithValue)
);

export const createAuthProvider = createAsyncThunk<AdminProviderDto, CreateAuthProviderRequest, RejectWithCode>("instanceSettings/createAuthProvider", (body, {rejectWithValue}) =>
  withErrorCode(() => API.createProvider(body), rejectWithValue)
);

export const deleteAuthProvider = createAsyncThunk<string, string, RejectWithCode>("instanceSettings/deleteAuthProvider", (id, {rejectWithValue}) =>
  withErrorCode(async () => {
    await API.deleteProvider(id);
    return id;
  }, rejectWithValue)
);

export const testAuthProviderDiscovery = createAsyncThunk<DiscoveryTestResult, string, RejectWithCode>(
  "instanceSettings/testAuthProviderDiscovery",
  (discoveryUrl, {rejectWithValue}) => withErrorCode(() => API.testProviderDiscovery(discoveryUrl), rejectWithValue)
);
