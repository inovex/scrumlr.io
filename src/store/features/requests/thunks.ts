import Socket from "sockette";
import {createAsyncThunk} from "@reduxjs/toolkit";
import {ApplicationState, retryable} from "store";
import {API} from "api";
import {SERVER_WEBSOCKET_PROTOCOL} from "config";
import {ACCOUNT_DELETED_CLOSE_CODE, leaveDeletedAccount} from "api/apiError";
import {permittedBoardAccess, anonymousJoinDisabled, bannedFromBoard, incorrectPassphrase, passphraseChallengeRequired, rejectedBoardAccess, tooManyJoinRequests} from "../board";

let socket: Socket | null = null;

export const pendingBoardAccessConfirmation = createAsyncThunk<void, {board: string; requestReference: string}, {state: ApplicationState}>(
  "requests/pendingBardAccessConfirmation",
  async (payload, {dispatch}) => {
    // change protocol of url
    const websocketURL = new URL(payload.requestReference);
    websocketURL.protocol = SERVER_WEBSOCKET_PROTOCOL;

    const requestSocket: Socket = new Socket(websocketURL.toString(), {
      timeout: 5000,
      maxAttempts: 0,
      onclose: (event: CloseEvent) => {
        // the account was deleted: closing cancels the reconnect, the page change drops the state of the person
        if (event.code === ACCOUNT_DELETED_CLOSE_CODE) {
          requestSocket.close();
          if (socket === requestSocket) {
            socket = null;
          }
          leaveDeletedAccount();
        }
      },
      onmessage: async (evt: MessageEvent<string>) => {
        const message = JSON.parse(evt.data);
        if (message === "SESSION_ACCEPTED") {
          dispatch(permittedBoardAccess(payload.board));
        } else if (message === "SESSION_REJECTED") {
          dispatch(rejectedBoardAccess());
        }
      },
    });
    socket = requestSocket;
  }
);

// was defined in board actions before
export const joinBoard = createAsyncThunk<void, {boardId: string; passphrase?: string}, {state: ApplicationState}>("requests/joinBoard", async (payload, {dispatch}) => {
  await retryable(
    () => API.joinBoard(payload.boardId, payload.passphrase),
    dispatch,
    () => joinBoard({...payload}),
    "joinBoard"
  ).then((r) => {
    switch (r.status) {
      case "ACCEPTED":
        dispatch(permittedBoardAccess(payload.boardId));
        if (socket) {
          socket.close();
          socket = null;
        }
        break;
      case "REJECTED":
        dispatch(rejectedBoardAccess());
        break;
      case "PASSPHRASE_REQUIRED":
        dispatch(passphraseChallengeRequired());
        break;
      case "WRONG_PASSPHRASE":
        dispatch(incorrectPassphrase());
        break;
      case "PENDING":
        dispatch(pendingBoardAccessConfirmation({board: payload.boardId, requestReference: r.joinRequestReference!}));
        break;
      case "TOO_MANY_JOIN_REQUESTS":
        dispatch(tooManyJoinRequests());
        break;
      case "BANNED":
        dispatch(bannedFromBoard());
        break;
      case "ANONYMOUS_JOIN_DISABLED":
        dispatch(anonymousJoinDisabled());
        break;
      default:
        break;
    }
  });
});

export const acceptJoinRequests = createAsyncThunk<void, string[], {state: ApplicationState}>("requests/acceptJoinRequests", async (payload, {dispatch, getState}) => {
  const boardId = getState().board.data!.id;

  await retryable(
    () => Promise.all(payload.map((userId) => API.acceptJoinRequest(boardId, userId))),
    dispatch,
    () => acceptJoinRequests(payload),
    "acceptJoinRequests"
  );
});

export const rejectJoinRequests = createAsyncThunk<void, string[], {state: ApplicationState}>("requests/rejectJoinRequests", async (payload, {dispatch, getState}) => {
  const boardId = getState().board.data!.id;

  await retryable(
    () => Promise.all(payload.map((userId) => API.rejectJoinRequest(boardId, userId))),
    dispatch,
    () => acceptJoinRequests(payload),
    "rejectJoinRequests"
  );
});
