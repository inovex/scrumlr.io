import {Mock} from "vitest";
import fc from "fast-check";
import {API} from "api";
import getTestStore from "utils/test/getTestStore";
import getTestApplicationState from "utils/test/getTestApplicationState";
import {setServerInfo} from "store/features/view";
import {editBoard, permittedBoardAccess, shareNote, stopSharing} from "../thunks";

type SocketOptions = {onmessage: (evt: MessageEvent<string>) => Promise<void> | void};
const socketInstances = vi.hoisted(() => [] as {options: SocketOptions}[]);

vi.mock("sockette", () => ({
  default: class {
    options: SocketOptions;

    constructor(_url: string, options: SocketOptions) {
      this.options = options;
      socketInstances.push(this);
    }

    json = vi.fn();

    close = vi.fn();
  },
}));

vi.mock("api", () => ({API: {editBoard: vi.fn()}}));

const TIMER_START = new Date("2026-12-08T10:00:00.000Z");
const TIMER_END = new Date("2026-12-08T10:05:00.000Z");

const storeWithRunningTimer = (serverTimeOffset = 0) => {
  const defaults = getTestApplicationState();
  return getTestStore({
    board: {...defaults.board, data: {...defaults.board.data!, timerStart: TIMER_START, timerEnd: TIMER_END, sharedNote: "test-notes-id-1"}},
    view: {...defaults.view, serverTimeOffset},
  });
};

const sentPayload = () => (API.editBoard as Mock).mock.calls[0][1];

describe("board thunks", () => {
  beforeEach(() => {
    (API.editBoard as Mock).mockResolvedValue({});
    socketInstances.length = 0;
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  describe("non-timer board updates do not overwrite the timer", () => {
    // The server persists timerStart/timerEnd whenever they are present. Sending the client's (possibly stale)
    // copy would revert a "+1 minute" or resurrect a cancelled timer set by another moderator in the meantime.
    type TestStore = ReturnType<typeof storeWithRunningTimer>;
    const thunks: [string, (store: TestStore) => Promise<unknown>][] = [
      ["shareNote", (store) => store.dispatch(shareNote("test-notes-id-1"))],
      ["stopSharing", (store) => store.dispatch(stopSharing())],
      ["editBoard", (store) => store.dispatch(editBoard({showAuthors: false}))],
    ];

    it.each(thunks)("%s does not send timerStart or timerEnd", async (_name, run) => {
      const store = storeWithRunningTimer(1234);

      await run(store);

      expect(API.editBoard).toHaveBeenCalledOnce();
      expect(sentPayload()).not.toHaveProperty("timerStart");
      expect(sentPayload()).not.toHaveProperty("timerEnd");
    });

    it("shareNote still sends the note to share and the current voting", async () => {
      const defaults = getTestApplicationState();
      const store = getTestStore({board: {...defaults.board, data: {...defaults.board.data!, showVoting: "voting-id"}}});

      await store.dispatch(shareNote("test-notes-id-1"));

      expect(API.editBoard).toHaveBeenCalledWith("test-board-id", {sharedNote: "test-notes-id-1", showVoting: "voting-id"});
    });

    it("stopSharing still sends the current voting and clears the shared note", async () => {
      const defaults = getTestApplicationState();
      const store = getTestStore({board: {...defaults.board, data: {...defaults.board.data!, showVoting: "voting-id", sharedNote: "test-notes-id-1"}}});

      await store.dispatch(stopSharing());

      // an explicit null is needed: an omitted sharedNote leaves the shared note on the server untouched
      expect(API.editBoard).toHaveBeenCalledWith("test-board-id", {sharedNote: null, showVoting: "voting-id"});
      expect(JSON.parse(JSON.stringify(sentPayload()))).toHaveProperty("sharedNote", null);
    });

    it("shareNote does not share notes in hidden columns", async () => {
      const defaults = getTestApplicationState();
      const store = getTestStore({columns: defaults.columns.map((c) => (c.id === "test-columns-id-1" ? {...c, visible: false} : c))});

      await store.dispatch(shareNote("test-notes-id-1"));

      expect(API.editBoard).not.toHaveBeenCalled();
    });

    it("shareNote only checks the column of the note to share", async () => {
      const defaults = getTestApplicationState();
      // another column is hidden, the note's own column stays visible
      const store = getTestStore({columns: defaults.columns.map((c) => (c.id === "test-columns-id-2" ? {...c, visible: false} : c))});

      await store.dispatch(shareNote("test-notes-id-1"));

      expect(API.editBoard).toHaveBeenCalledOnce();
    });

    it("shareNote ignores unknown notes", async () => {
      const store = getTestStore();

      const result = await store.dispatch(shareNote("unknown-note"));

      expect(shareNote.fulfilled.match(result)).toBe(true);
      expect(API.editBoard).not.toHaveBeenCalled();
    });

    it("editBoard still sends the requested settings", async () => {
      const store = storeWithRunningTimer();

      await store.dispatch(editBoard({showAuthors: false, name: "renamed"}));

      expect(sentPayload()).toMatchObject({showAuthors: false, name: "renamed", sharedNote: "test-notes-id-1"});
    });
  });

  describe("permittedBoardAccess", () => {
    const receive = async (message: unknown) => {
      await socketInstances[0].options.onmessage({data: JSON.stringify(message)} as MessageEvent<string>);
    };

    const resolveServerInfo = (store: ReturnType<typeof getTestStore>, serverTime: number) => {
      store.dispatch(
        setServerInfo.fulfilled(
          {
            serverTime,
            enabledAuthProvider: [],
            anonymousLoginDisabled: false,
            allowAnonymousCustomTemplates: false,
            allowAnonymousBoardCreation: false,
            allowAnonymousHistory: false,
            feedbackEnabled: false,
          },
          "req",
          undefined
        )
      );
    };

    it("applies the server time offset that becomes known after the socket was opened", async () => {
      await fc.assert(
        fc.asyncProperty(fc.integer({min: -3_600_000, max: 3_600_000}), fc.integer({min: 0, max: 3_600_000}), async (offset, durationMs) => {
          socketInstances.length = 0;
          const store = getTestStore();
          await store.dispatch(permittedBoardAccess("test-board-id"));

          // /info resolves only now, after the socket has been opened
          resolveServerInfo(store, Date.now() - offset);
          const liveOffset = store.getState().view.serverTimeOffset;

          const serverStart = new Date("2026-12-08T10:00:00.000Z");
          const serverEnd = new Date(serverStart.getTime() + durationMs);
          await receive({type: "BOARD_TIMER_UPDATED", data: {...getTestApplicationState().board.data, timerStart: serverStart, timerEnd: serverEnd}});

          const board = store.getState().board.data!;
          expect(new Date(board.timerStart!).getTime()).toBe(serverStart.getTime() + liveOffset);
          expect(new Date(board.timerEnd!).getTime()).toBe(serverEnd.getTime() + liveOffset);
        }),
        {numRuns: 50}
      );
    });

    it("applies the live server time offset to BOARD_UPDATED as well", async () => {
      const store = getTestStore();
      await store.dispatch(permittedBoardAccess("test-board-id"));
      resolveServerInfo(store, Date.now() - 90_000);
      const liveOffset = store.getState().view.serverTimeOffset;

      await receive({type: "BOARD_UPDATED", data: {...getTestApplicationState().board.data, name: "renamed", timerStart: TIMER_START, timerEnd: TIMER_END}});

      expect(store.getState().board.data!.name).toBe("renamed");

      expect(new Date(store.getState().board.data!.timerEnd!).getTime()).toBe(TIMER_END.getTime() + liveOffset);
    });
  });
});
