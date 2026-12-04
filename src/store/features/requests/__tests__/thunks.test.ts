import {Mock} from "vitest";
import {API} from "api";
import getTestStore from "utils/test/getTestStore";
import {joinBoard} from "../thunks";

vi.mock("api", () => ({
  API: {
    joinBoard: vi.fn(),
  },
}));

describe("joinBoard", () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it("marks the board as closed to anonymous users when the server forbids anonymous joins", async () => {
    (API.joinBoard as Mock).mockResolvedValue({status: "ANONYMOUS_JOIN_DISABLED"});
    const store = getTestStore({board: {status: "pending"}});

    await store.dispatch(joinBoard({boardId: "board-id"}));

    expect(store.getState().board.status).toBe("anonymous_join_disabled");
  });

  it("still marks the user as banned for a plain ban", async () => {
    (API.joinBoard as Mock).mockResolvedValue({status: "BANNED"});
    const store = getTestStore({board: {status: "pending"}});

    await store.dispatch(joinBoard({boardId: "board-id"}));

    expect(store.getState().board.status).toBe("banned");
  });
});
