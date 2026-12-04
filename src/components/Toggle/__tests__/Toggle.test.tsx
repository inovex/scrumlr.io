import {render} from "@testing-library/react";
import {Toggle} from "../Toggle";

// the toggle is purely visual; its on/off state is exposed as `data-state` for styling and must not depend on `disabled`
const renderedToggle = (element: React.ReactElement) => render(element).container.firstElementChild;

describe("Toggle", () => {
  it.each([
    [true, "on"],
    [false, "off"],
  ])("shows active=%s as %s", (active, state) => {
    expect(renderedToggle(<Toggle active={active} />)).toHaveAttribute("data-state", state);
  });

  it("keeps showing the on state while it is disabled, so a locked switch that is on never looks off", () => {
    expect(renderedToggle(<Toggle active disabled />)).toHaveAttribute("data-state", "on");
  });

  it("keeps showing the off state while it is disabled", () => {
    expect(renderedToggle(<Toggle active={false} disabled />)).toHaveAttribute("data-state", "off");
  });
});
