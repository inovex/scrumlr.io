import {screen} from "@testing-library/react";
import {Mock} from "vitest";
import {Provider} from "react-redux";
import {API} from "api";
import {renderWithContext} from "testUtils";
import getTestStore from "utils/test/getTestStore";
import {BoardGuard} from "../BoardGuard";

vi.mock("api", () => ({
  API: {
    joinBoard: vi.fn(),
  },
}));

describe("BoardGuard", () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it("explains that an account is required when anonymous users may not join the board", async () => {
    (API.joinBoard as Mock).mockResolvedValue({status: "ANONYMOUS_JOIN_DISABLED"});

    renderWithContext(
      <Provider store={getTestStore({board: {status: "pending"}})}>
        <BoardGuard />
      </Provider>,
      {context: undefined, initialRouteEntries: ["/board/board-id"], currentPath: "/board/:boardId"}
    );

    expect(await screen.findByText(/only open to people signed in with an account/i)).toBeInTheDocument();
    expect(screen.queryByText(/excluded from this session/i)).not.toBeInTheDocument();
    expect(API.joinBoard).toHaveBeenCalledWith("board-id", undefined);
  });
});
