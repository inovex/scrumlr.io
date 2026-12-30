import {fireEvent, render, screen} from "@testing-library/react";
import {NoteInput} from "components/NoteInput";
import {I18nextProvider} from "react-i18next";
import {Provider} from "react-redux";
import getTestStore from "utils/test/getTestStore";
import getTestParticipant from "utils/test/getTestParticipant";
import getTestApplicationState from "utils/test/getTestApplicationState";
import i18nTest from "i18nTest";
import i18n from "i18next";

const {getKlipyGifsMock} = vi.hoisted(() => ({getKlipyGifsMock: vi.fn()}));

vi.mock("api/klipy", () => ({
  getKlipyGifs: getKlipyGifsMock,
  isKlipyConfigured: () => true,
  KLIPY_PAGE_SIZE: 24,
}));

vi.mock("utils/hooks/useImageChecker.ts", () => ({
  useImageChecker: () => false,
}));

// submitting a note would otherwise dispatch the real thunk and fire an HTTP request at the dev server.
// usually this isn't an issue since we often use callback functions which are easily interceptable using spies.
// but this isn't the case here, and the component does the dispatching itself, and the thunk is explicitly triggered; so we mock it like this
vi.mock("store/features/notes/thunks", async () => {
  const actual = await vi.importActual<typeof import("store/features/notes/thunks")>("store/features/notes/thunks");
  return {
    ...actual,
    addNote: vi.fn(() => ({type: "notes/addNote"})),
  };
});

const createNoteInput = (columnId: string) => {
  const store = getTestStore();
  const column = store.getState().columns.find((c) => c.id === columnId)!;
  return render(
    <I18nextProvider i18n={i18nTest}>
      <Provider store={store}>
        <NoteInput column={column} />
      </Provider>
    </I18nextProvider>
  );
};

describe("Note Input", () => {
  beforeEach(() => {
    globalThis.IntersectionObserver = vi.fn(
      () =>
        ({
          observe: vi.fn(),
          disconnect: vi.fn(),
        }) as unknown as IntersectionObserver
    );
  });

  test("should render correctly", () => {
    const {container} = createNoteInput("test-columns-id-1");
    expect(container.firstChild).toMatchSnapshot();
  });

  test("note length", () => {
    const {container} = createNoteInput("test-columns-id-1");

    // less works as expected
    fireEvent.change(container.querySelector(".note-input__input")!, {target: {value: "1234"}});
    fireEvent.keyDown(container.querySelector(".note-input__input")!, {key: "Enter", code: "Enter", charCode: 13});

    // Exact works as expected
    fireEvent.change(container.querySelector(".note-input__input")!, {target: {value: "12345"}});
    fireEvent.keyDown(container.querySelector(".note-input__input")!, {key: "Enter", code: "Enter", charCode: 13});

    // More than the limit works as expected
    fireEvent.change(container.querySelector(".note-input__input")!, {target: {value: "123456"}});
    fireEvent.keyDown(container.querySelector(".note-input__input")!, {key: "Enter", code: "Enter", charCode: 13});
  });

  test("should show the character count indicator for a long note", () => {
    const {container} = createNoteInput("test-columns-id-1");

    expect(container.querySelector(".character-count-indicator")).toBeNull();

    fireEvent.change(container.querySelector(".note-input__input")!, {target: {value: "a".repeat(1536)}});

    expect(container.querySelector(".character-count-indicator")).toHaveTextContent("1536/2048");
  });

  test("selecting a GIF puts its full media URL in the note input", async () => {
    getKlipyGifsMock.mockResolvedValueOnce([
      {
        id: "gif-1",
        title: "Hello there",
        previewUrl: "https://static.klipy.com/hello.webp",
        url: "https://static.klipy.com/hello.gif",
      },
    ]);

    const {container} = createNoteInput("test-columns-id-1");
    fireEvent.click(screen.getByRole("button", {name: i18nTest.t("NoteInput.gifPickerTitle")}));

    fireEvent.click(await screen.findByRole("button", {name: "Hello there"}));

    expect((container.querySelector(".note-input__input") as HTMLTextAreaElement).value).toBe("https://static.klipy.com/hello.gif");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  // why is this so over-complicated and weird?? TODO fix this mess
  it.skip("should be disabled if the board is locked and the client is participant", () => {
    const _store = getTestStore({
      board: {
        status: "ready",
        data: {
          id: "test-board-id",
          name: "test-board-name",
          accessPolicy: "PUBLIC",
          showAuthors: true,
          showNotesOfOtherUsers: true,
          showNoteReactions: true,
          allowStacking: true,
          isLocked: true,
        },
      },
      participants: {
        self: getTestParticipant({role: "PARTICIPANT"}),
        others: [],
      },
    });

    createNoteInput("test-columns-id-1");
    // expect(container.get(i18n.t("NoteInput.placeholder"))).toBeDisabled();
    // expect(container.queryByTitle(i18n.t("NoteInput.create"))).toBeDisabled();
  });

  // same here, I don't understand at all why you would do this
  it.skip("should not be disabled if the board is locked and the client is moderator", () => {
    const store = getTestStore({
      board: {
        status: "ready",
        data: {
          id: "test-board-id",
          name: "test-board-name",
          accessPolicy: "PUBLIC",
          showAuthors: true,
          showNotesOfOtherUsers: true,
          showNoteReactions: true,
          allowStacking: true,
          isLocked: true,
        },
      },
      participants: {
        self: getTestParticipant({role: "MODERATOR"}),
        others: [],
      },
    });
    render(
      <I18nextProvider i18n={i18nTest}>
        <Provider store={store}>
          <NoteInput column={getTestApplicationState().columns[0]} />
        </Provider>
      </I18nextProvider>
    );
    expect(screen.queryByPlaceholderText(i18n.t("NoteInput.placeholder"))).not.toBeDisabled();
    expect(screen.queryByTitle(i18n.t("NoteInput.create"))).not.toBeDisabled();
  });
});
