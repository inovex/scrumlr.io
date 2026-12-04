import {getFromStorage} from "utils/storage";
import {
  BOARD_REACTIONS_ENABLE_STORAGE_KEY,
  HOTKEY_NOTIFICATIONS_ENABLE_STORAGE_KEY,
  SNOWFALL_NOTIFICATION_STORAGE_KEY,
  SNOWFALL_STORAGE_KEY,
  THEME_STORAGE_KEY,
} from "constants/storage";
import {createReducer} from "@reduxjs/toolkit";
import {Theme, ViewState} from "./types";
import {leaveBoard} from "../board";
import {setHotkeyState, setModerating, setRoute} from "./actions";
import {updatedParticipant} from "../participants";
import {onNoteBlur, onNoteFocus} from "../notes";
import {
  disableHotkeyNotifications,
  disableSnowfall,
  enableHotkeyNotifications,
  enableSnowfall,
  setLanguage,
  setServerInfo,
  setShowBoardReactions,
  setSnowfallNotification,
  setTheme,
} from "./thunks";

const initialState: ViewState = {
  moderating: false,
  serverTimeOffset: 0,
  anonymousLoginDisabled: false,
  allowAnonymousCustomTemplates: false,
  allowAnonymousBoardCreation: false,
  allowAnonymousHistory: false,
  allowAnonymousJoin: true,
  boardDefaults: {accessPolicy: "PUBLIC", showAuthors: true, showNotesOfOtherUsers: true, showNoteReactions: true, allowStacking: true},
  allowedAccessPolicies: ["PUBLIC", "BY_INVITE", "BY_PASSPHRASE"],
  loginProviders: [],
  enabledAuthProvider: [],
  feedbackEnabled: false,
  hotkeysAreActive: true,
  noteFocused: false,
  hotkeyNotificationsEnabled: getFromStorage(HOTKEY_NOTIFICATIONS_ENABLE_STORAGE_KEY) !== "false",
  showBoardReactions: getFromStorage(BOARD_REACTIONS_ENABLE_STORAGE_KEY) !== "false",
  theme: (getFromStorage(THEME_STORAGE_KEY) as Theme) ?? "auto",
  snowfallEnabled: getFromStorage(SNOWFALL_STORAGE_KEY) !== "false",
  snowfallNotificationEnabled: getFromStorage(SNOWFALL_NOTIFICATION_STORAGE_KEY) !== "false",
};

export const viewReducer = createReducer(initialState, (builder) =>
  builder
    .addCase(leaveBoard.fulfilled, (state) => {
      state.moderating = false;
    })
    .addCase(setModerating, (state, action) => {
      state.moderating = action.payload;
    })
    .addCase(setLanguage.fulfilled, (state, action) => {
      state.language = action.payload;
    })
    .addCase(setTheme.fulfilled, (state, action) => {
      state.theme = action.payload;
    })
    .addCase(setServerInfo.fulfilled, (state, action) => {
      state.anonymousLoginDisabled = action.payload.anonymousLoginDisabled;
      state.enabledAuthProvider = action.payload.enabledAuthProvider;
      state.allowAnonymousCustomTemplates = action.payload.allowAnonymousCustomTemplates;
      state.allowAnonymousBoardCreation = action.payload.allowAnonymousBoardCreation;
      state.allowAnonymousHistory = action.payload.allowAnonymousHistory;
      state.serverTimeOffset = Date.now() - action.payload.serverTime;
      state.feedbackEnabled = action.payload.feedbackEnabled;
      state.allowAnonymousJoin = action.payload.allowAnonymousJoin;
      state.boardDefaults = action.payload.boardDefaults;
      state.allowedAccessPolicies = action.payload.allowedAccessPolicies;
      state.loginProviders = action.payload.loginProviders;
    })
    .addCase(setRoute, (state, action) => {
      state.route = action.payload;
    })
    .addCase(updatedParticipant, (state, action) => {
      if (action.payload.participant.user.id === action.payload.self.id && action.payload.participant.role === "PARTICIPANT" && state.moderating) {
        state.moderating = false;
      }
    })
    .addCase(setHotkeyState, (state, action) => {
      state.hotkeysAreActive = action.payload;
    })
    .addCase(onNoteFocus, (state) => {
      state.noteFocused = true;
    })
    .addCase(onNoteBlur, (state) => {
      state.noteFocused = false;
    })
    .addCase(enableHotkeyNotifications.fulfilled, (state) => {
      state.hotkeyNotificationsEnabled = true;
    })
    .addCase(disableHotkeyNotifications.fulfilled, (state) => {
      state.hotkeyNotificationsEnabled = false;
    })
    .addCase(setShowBoardReactions.fulfilled, (state, action) => {
      state.showBoardReactions = action.payload;
    })
    .addCase(enableSnowfall.fulfilled, (state) => {
      state.snowfallEnabled = true;
    })
    .addCase(disableSnowfall.fulfilled, (state) => {
      state.snowfallEnabled = false;
    })
    .addCase(setSnowfallNotification.fulfilled, (state, action) => {
      state.snowfallNotificationEnabled = action.payload;
    })
);
