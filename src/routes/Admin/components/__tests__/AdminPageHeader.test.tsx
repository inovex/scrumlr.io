import {screen} from "@testing-library/react";
import {render} from "testUtils";
import {AdminPageHeader} from "../AdminPageHeader";

describe("AdminPageHeader", () => {
  it("shows the title as the only top level heading of the page with its description and actions", () => {
    render(<AdminPageHeader title="Sign-in providers" description="Ways people can sign in to this instance." actions={<button type="button">Add provider</button>} />);

    const headings = screen.getAllByRole("heading", {level: 1});
    expect(headings).toHaveLength(1);
    expect(headings[0]).toHaveAccessibleName("Sign-in providers");
    expect(screen.getByText("Ways people can sign in to this instance.")).toBeInTheDocument();
    expect(screen.getByRole("button", {name: "Add provider"})).toBeInTheDocument();
  });

  it("moves the focus to the heading when the page is opened, so screen readers announce the new page", () => {
    render(<AdminPageHeader title="Anonymous access" />);

    expect(screen.getByRole("heading", {level: 1, name: "Anonymous access"})).toHaveFocus();
  });
});
