import {Mock} from "vitest";
import {API} from "api";
import {ApiError} from "api/apiError";
import {Toast} from "utils/Toast";
import getTestStore from "utils/test/getTestStore";
import {createBoardFromTemplate, editBoard} from "store/features/board/thunks";
import {TemplateWithColumns, TemplateType} from "store/features/templates/types";
import {LEAN_COFFEE, loadTemplateTranslations, SPRINT_RETRO, TEAM_RETRO} from "store/features/templates/__tests__/instanceTemplateFixtures";

vi.mock("api", () => ({
  API: {
    createBoard: vi.fn(),
    editBoard: vi.fn(),
  },
}));
vi.mock("utils/Toast", () => ({Toast: {error: vi.fn(), success: vi.fn(), info: vi.fn()}}));

const POLICY_NOT_ALLOWED = /access setting is not allowed on this instance/i;

const withType = (templateWithColumns: TemplateWithColumns, type: TemplateType): TemplateWithColumns => ({
  ...templateWithColumns,
  template: {...templateWithColumns.template, type},
});

// arguments of the single API.createBoard call: name, description, access policy, columns
const createdBoard = () => {
  expect(API.createBoard).toHaveBeenCalledTimes(1);
  const [name, description, accessPolicy, columns] = (API.createBoard as Mock).mock.calls[0];
  return {name, description, accessPolicy, columnNames: (columns as {name: string}[]).map((column) => column.name)};
};

describe("createBoardFromTemplate", () => {
  beforeAll(() => {
    loadTemplateTranslations();
  });

  beforeEach(() => {
    (API.createBoard as Mock).mockResolvedValue("new-board-id");
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it("creates a board from a seeded recommended template with translated name, description and column names", async () => {
    const store = getTestStore();

    await store.dispatch(createBoardFromTemplate({templateWithColumns: withType(LEAN_COFFEE, "RECOMMENDED"), accessPolicy: {policy: "PUBLIC"}}));

    const board = createdBoard();
    expect(board.name).toBe("Lean Coffee");
    expect(board.description).toBe("A flexible discussion method without a fixed agenda. Ideal for identifying & discussing important topics.");
    expect(board.columnNames).toEqual(["Lean Coffee", "Actions"]);
    expect(board.accessPolicy).toEqual({policy: "PUBLIC"});
  });

  it("creates a board from a recommended template with plain-text names using these names", async () => {
    const store = getTestStore();

    await store.dispatch(createBoardFromTemplate({templateWithColumns: withType(TEAM_RETRO, "RECOMMENDED"), accessPolicy: {policy: "BY_INVITE"}}));

    const board = createdBoard();
    expect(board.name).toBe("Team Retro");
    expect(board.description).toBe("Our own format");
    expect(board.columnNames).toEqual(["Went well", "To improve"]);
  });

  it("keeps plain-text names containing colons and dots unchanged", async () => {
    const store = getTestStore();

    await store.dispatch(createBoardFromTemplate({templateWithColumns: withType(SPRINT_RETRO, "RECOMMENDED"), accessPolicy: {policy: "PUBLIC"}}));

    const board = createdBoard();
    expect(board.name).toBe("Retro: Sprint 4.2");
    expect(board.description).toBe("Status: done. Really.");
    expect(board.columnNames).toEqual(["Q&A: open points.", "Next steps"]);
  });

  it("uses the texts of custom templates as they are, even if they look like translation keys", async () => {
    const store = getTestStore();

    await store.dispatch(createBoardFromTemplate({templateWithColumns: withType(LEAN_COFFEE, "CUSTOM"), accessPolicy: {policy: "PUBLIC"}}));

    expect(createdBoard().name).toBe("template.lean_coffee.name");
  });

  it("explains that the chosen access setting is not allowed when the server rejects it", async () => {
    (API.createBoard as Mock).mockRejectedValue(new ApiError("unable to create board", 400, "ACCESS_POLICY_NOT_ALLOWED"));
    const store = getTestStore();

    const result = await store.dispatch(createBoardFromTemplate({templateWithColumns: withType(TEAM_RETRO, "RECOMMENDED"), accessPolicy: {policy: "PUBLIC"}}));

    expect(result.meta.requestStatus).toBe("rejected");
    expect(Toast.error).toHaveBeenCalledWith(expect.objectContaining({title: expect.stringMatching(POLICY_NOT_ALLOWED)}));
  });

  it("keeps the general error message for other failures", async () => {
    (API.createBoard as Mock).mockRejectedValue(new ApiError("unable to create board", 500));
    const store = getTestStore();

    await store.dispatch(createBoardFromTemplate({templateWithColumns: withType(TEAM_RETRO, "RECOMMENDED"), accessPolicy: {policy: "PUBLIC"}}));

    expect(Toast.error).toHaveBeenCalledWith(expect.objectContaining({title: expect.stringMatching(/trouble creating the board/i)}));
  });
});

describe("editBoard", () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it("explains that the access setting is not allowed when the server rejects the new policy", async () => {
    (API.editBoard as Mock).mockRejectedValue(new ApiError("unable to update board", 400, "ACCESS_POLICY_NOT_ALLOWED"));
    const store = getTestStore();

    await store.dispatch(editBoard({accessPolicy: "BY_INVITE"}));

    expect(Toast.error).toHaveBeenCalledWith(expect.objectContaining({title: expect.stringMatching(POLICY_NOT_ALLOWED)}));
  });

  it("keeps the general error message for other failures", async () => {
    (API.editBoard as Mock).mockRejectedValue(new ApiError("unable to update board", 500));
    const store = getTestStore();

    await store.dispatch(editBoard({accessPolicy: "BY_INVITE"}));

    expect(Toast.error).toHaveBeenCalledWith(expect.objectContaining({title: expect.stringMatching(/trouble updating the board/i)}));
  });
});
