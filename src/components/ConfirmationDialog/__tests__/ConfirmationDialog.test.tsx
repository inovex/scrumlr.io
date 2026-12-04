import {screen} from "@testing-library/react";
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
});
