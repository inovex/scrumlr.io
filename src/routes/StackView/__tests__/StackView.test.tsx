import {act, fireEvent, render} from "@testing-library/react";
import {createMemoryHistory} from "history";
import {Suspense} from "react";
import {I18nextProvider} from "react-i18next";
import {Provider} from "react-redux";
import {Router} from "react-router";
import * as reactRouter from "react-router";
import i18nTest from "i18nTest";
import {StackView} from "../StackView";
import {ApplicationState} from "store";
import {deletedNote} from "store/features/notes/actions";
import {deletedColumn} from "store/features/columns/actions";
import getTestStore from "utils/test/getTestStore";
import {Toast} from "utils/Toast";

vi.mock("utils/Toast", () => ({Toast: {info: vi.fn()}}));

vi.mock("utils/hooks/useImageChecker.ts", async () => ({
  useImageChecker: () => false,
}));

vi.mock("react-router", async () => {
  const actual = await vi.importActual<typeof import("react-router")>("react-router");
  return {
    ...actual,
    useParams: vi.fn(),
    useNavigate: vi.fn(),
  };
});

const BOARD_ID = "test-board-id";
const NOTE_ID = "test-notes-id-1";

const createStackView = (overwrite?: Partial<ApplicationState>, store = getTestStore(overwrite)) => {
  const history = createMemoryHistory();
  return (
    <Suspense fallback={<div>fallback</div>}>
      <I18nextProvider i18n={i18nTest}>
        <Provider store={store}>
          <Router location={history.location} navigator={history}>
            <StackView />
          </Router>
        </Provider>
      </I18nextProvider>
    </Suspense>
  );
};

describe("StackView", () => {
  beforeEach(() => {
    const portal = global.document.createElement("div");
    portal.setAttribute("id", "portal");
    global.document.querySelector("body")!.appendChild(portal);
    vi.spyOn(reactRouter, "useParams").mockReturnValue({boardId: BOARD_ID, noteId: NOTE_ID});
  });

  describe("display", () => {
    it("should display the column name", () => {
      const {container} = render(createStackView(), {container: global.document.querySelector("#portal")!});
      expect(container.firstChild).toHaveTextContent("test-columns-name-1");
    });

    it("should display the note itself", () => {
      const {container} = render(createStackView(), {container: global.document.querySelector("#portal")!});
      expect(container.firstChild).toHaveTextContent("Lorem Ipsum");
    });
  });

  describe("side effects", () => {
    it("should navigate to board route on close", () => {
      const mockedUsedNavigate = vi.fn();
      vi.spyOn(reactRouter, "useNavigate").mockImplementationOnce(() => mockedUsedNavigate);

      const {container} = render(createStackView(), {container: global.document.querySelector("#portal")!});
      expect(container.querySelector(".stack-view__portal")).not.toBeNull();
      fireEvent.click(container.querySelector(".stack-view__portal")!);
      expect(mockedUsedNavigate).toHaveBeenCalledWith(`/board/${BOARD_ID}`);
    });

    it("should show the note deleted toast when the displayed note is deleted", () => {
      const store = getTestStore();
      render(createStackView(undefined, store), {container: global.document.querySelector("#portal")!});

      act(() => store.dispatch(deletedNote(NOTE_ID)));

      expect(Toast.info).toHaveBeenCalledWith(expect.objectContaining({title: i18nTest.t("Toast.noteDeleted")}));
      expect(Toast.info).not.toHaveBeenCalledWith(expect.objectContaining({title: i18nTest.t("Toast.columnHidden")}));
    });

    it("should only show the column hidden toast when the displayed note's column is deleted", () => {
      const store = getTestStore();
      render(createStackView(undefined, store), {container: global.document.querySelector("#portal")!});

      act(() => store.dispatch(deletedColumn("test-columns-id-1")));

      expect(Toast.info).toHaveBeenCalledWith(expect.objectContaining({title: i18nTest.t("Toast.columnHidden")}));
      expect(Toast.info).not.toHaveBeenCalledWith(expect.objectContaining({title: i18nTest.t("Toast.noteDeleted")}));
    });
  });
});
