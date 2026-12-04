import {screen, waitFor} from "@testing-library/react";
import {render} from "testUtils";
import {ConfirmationDialog} from "../ConfirmationDialog";

describe("<ConfirmationDialog />", () => {
  beforeEach(() => {
    const portal = global.document.createElement("div");
    portal.setAttribute("id", "portal");
    global.document.querySelector("body")!.appendChild(portal);
  });

  test("snapshot test", () => {
    const {container} = render(<ConfirmationDialog title="headline" onAcceptLabel="accept" onDeclineLabel="decline" onAccept={vi.fn()} onDecline={vi.fn()} />, {
      container: global.document.querySelector("#portal")!,
    });
    expect(container.firstChild).toMatchSnapshot();
  });

  // the danger color is defined in the stylesheet for the modifier class only, so the class is the contract of the variant
  test("shows the accept button of a destructive confirmation in the danger color", () => {
    render(<ConfirmationDialog title="Remove it?" onAcceptLabel="Remove" onDeclineLabel="Cancel" onAccept={vi.fn()} onDecline={vi.fn()} variant="danger" />, {
      container: global.document.querySelector("#portal")!,
    });

    expect(screen.getByRole("button", {name: "Remove"})).toHaveClass("confirmation-dialog__button--danger");
    expect(screen.getByRole("button", {name: "Cancel"})).not.toHaveClass("confirmation-dialog__button--danger");
  });

  test("keeps the default color of the accept button without a variant", () => {
    render(<ConfirmationDialog title="Continue?" onAcceptLabel="Yes" onDeclineLabel="No" onAccept={vi.fn()} onDecline={vi.fn()} />, {
      container: global.document.querySelector("#portal")!,
    });

    expect(screen.getByRole("button", {name: "Yes"})).not.toHaveClass("confirmation-dialog__button--danger");
  });

  test("keeps the other choices of a destructive confirmation neutral", () => {
    render(
      <ConfirmationDialog
        title="Remove it?"
        onAcceptLabel="Remove"
        onDeclineLabel="Cancel"
        onExtraOptionLabel="Disable instead"
        onExtraOption={vi.fn()}
        onAccept={vi.fn()}
        onDecline={vi.fn()}
        variant="danger"
      />,
      {container: global.document.querySelector("#portal")!}
    );

    expect(screen.getByRole("button", {name: "Cancel"})).toHaveClass("confirmation-dialog__button--neutral");
    expect(screen.getByRole("button", {name: "Disable instead"})).toHaveClass("confirmation-dialog__button--neutral");
    expect(screen.getByRole("button", {name: "Disable instead"})).not.toHaveClass("confirmation-dialog__button--danger");
  });

  describe("initial focus", () => {
    test("focuses the decline button when the dialog opens, so a destructive action is not confirmed by accident", async () => {
      render(<ConfirmationDialog title="Remove it?" onAcceptLabel="Remove" onDeclineLabel="Cancel" onAccept={vi.fn()} onDecline={vi.fn()} initialFocus="decline" />, {
        container: global.document.querySelector("#portal")!,
      });

      await waitFor(() => expect(screen.getByRole("button", {name: "Cancel"})).toHaveFocus());
    });

    test("focuses none of its buttons without an initial focus", async () => {
      render(<ConfirmationDialog title="Continue?" onAcceptLabel="Yes" onDeclineLabel="No" onAccept={vi.fn()} onDecline={vi.fn()} />, {
        container: global.document.querySelector("#portal")!,
      });

      // give a focus change a chance to happen
      await new Promise((resolve) => {
        setTimeout(resolve, 0);
      });
      expect(screen.getByRole("button", {name: "No"})).not.toHaveFocus();
      expect(screen.getByRole("button", {name: "Yes"})).not.toHaveFocus();
    });
  });
});
