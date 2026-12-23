import {Provider} from "react-redux";
import {screen} from "@testing-library/dom";
import {HeaderMenu} from "components/BoardHeader/HeaderMenu";
import {render} from "testUtils";
import getTestStore from "utils/test/getTestStore";
import i18n from "i18nTest";

Object.defineProperty(navigator, "clipboard", {
  value: {
    writeText: vi.fn(),
  },
  configurable: true,
});

vi.mock("utils/export", async () => ({
  exportAsJSON: vi.fn(),
  exportAsCSV: vi.fn(),
  exportAsCSVZip: vi.fn(),
}));

vi.mock("file-saver", async () => ({saveAs: vi.fn()}));

const createHeaderMenu = (currentUserIsModerator: boolean) => {
  return (
    <Provider store={getTestStore()}>
      <HeaderMenu open onClose={() => undefined} userRole={currentUserIsModerator ? "MODERATOR" : "PARTICIPANT"} />
    </Provider>
  );
};

describe("<HeaderMenu/>", () => {
  beforeEach(() => {
    const portal = global.document.createElement("div");
    portal.setAttribute("id", "portal");
    global.document.querySelector("body")!.appendChild(portal);
  });

  describe("should render correctly", () => {
    test("for moderator", () => {
      const {container} = render(createHeaderMenu(true), {container: global.document.querySelector("#portal")!});
      expect(container).toMatchSnapshot();
    });

    test("for participants", () => {
      const {container} = render(createHeaderMenu(false), {container: global.document.querySelector("#portal")!});
      expect(container).toMatchSnapshot();
    });

    describe("BoardOption.AllowNoteRepositioningOption", () => {
      test("Allow moving notes has correct label", () => {
        render(createHeaderMenu(true), {container: global.document.querySelector("#portal")!});
        expect(screen.getByTestId("moving")).not.toBeNull();

        const label = screen.getByTestId("moving")!.querySelector("span")!;
        expect(label).toHaveClass("board-option-button__label");
        expect(label.innerHTML).toEqual("Allow moving notes");
      });

      test("is shown before show authors for moderators", () => {
        render(createHeaderMenu(true), {container: global.document.querySelector("#portal")!});
        const moving = screen.getByTestId("moving");
        const author = screen.getByTestId("author");
        expect(moving.compareDocumentPosition(author)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
      });
    });

    describe("BoardOption.ShowAuthorOption", () => {
      test("Hide authors has correct label", () => {
        render(createHeaderMenu(true), {container: global.document.querySelector("#portal")!});
        expect(screen.getByTestId("author")).not.toBeNull();

        const label = screen.getByTestId("author")!.querySelector("span")!;
        expect(label).toHaveClass("board-option-button__label");
        expect(label.innerHTML).toEqual("Show authors of notes");
      });
    });

    describe("BoardOption.ShowNotesOfOtherUserOption", () => {
      test("Hide notes has correct label", () => {
        render(createHeaderMenu(true), {container: global.document.querySelector("#portal")!});
        expect(screen.getByTestId("note")).not.toBeNull();

        const label = screen.getByTestId("note")!.querySelector("span")!;
        expect(label).toHaveClass("board-option-button__label");
        expect(label.innerHTML).toEqual("Show notes of other users");
      });
    });

    describe("BoardOption.ShowHiddenColumnsOption", () => {
      test("Show columns has correct label", () => {
        render(createHeaderMenu(true), {container: global.document.querySelector("#portal")!});
        expect(screen.getByTestId("column")).not.toBeNull();

        const label = screen.getByTestId("column")!.querySelector("span")!;
        expect(label).toHaveClass("board-option-button__label");
        expect(label.innerHTML).toEqual("Show hidden columns for me");
      });
    });

    describe("Allow participant changes", () => {
      it("should display button if participant has moderation permission", () => {
        render(createHeaderMenu(true), {container: global.document.querySelector("#portal")!});
        expect(screen.queryByText(i18n.t("BoardSettings.IsLocked"))).toBeInTheDocument();
      });

      it("should not display button if participant does not have moderation permission", () => {
        render(createHeaderMenu(false), {container: global.document.querySelector("#portal")!});
        expect(screen.queryByText(i18n.t("BoardSettings.IsLocked"))).not.toBeInTheDocument();
      });
    });
  });
});
