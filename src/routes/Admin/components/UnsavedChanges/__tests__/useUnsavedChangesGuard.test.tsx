import {render, screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {I18nextProvider} from "react-i18next";
import {Link, MemoryRouter, Route, Routes} from "react-router";
import i18n from "i18nTest";
import {useUnsavedChangesGuard} from "../useUnsavedChangesGuard";

const LEAVE_DIALOG = /discard unsaved changes/i;

const Page = ({hasUnsavedChanges}: {hasUnsavedChanges: boolean}) => {
  const dialog = useUnsavedChangesGuard(hasUnsavedChanges);
  return (
    <div className="admin">
      <h1>Page with changes</h1>
      <Link to="/admin/other">Other section</Link>
      <a href="mailto:support@example.com">Write to support</a>
      <a href="tel:+491234567">Call support</a>
      <a href="https://elsewhere.example.org/docs">Documentation elsewhere</a>
      {dialog}
    </div>
  );
};

const renderPage = (hasUnsavedChanges = true) =>
  render(
    <I18nextProvider i18n={i18n}>
      <MemoryRouter initialEntries={["/admin/page"]}>
        <Routes>
          <Route path="/admin/page" element={<Page hasUnsavedChanges={hasUnsavedChanges} />} />
          <Route path="/admin/other" element={<h1>Other section</h1>} />
        </Routes>
      </MemoryRouter>
    </I18nextProvider>
  );

const closingIsHeldBack = () => {
  const event = new Event("beforeunload", {cancelable: true});
  window.dispatchEvent(event);
  return event.defaultPrevented;
};

// a click on a link that the guard lets through; returns whether the browser would follow it
const clickPassesThrough = (link: HTMLElement) => {
  let followed = false;
  const observe = (event: MouseEvent) => {
    followed = !event.defaultPrevented;
    // jsdom can't follow these links
    event.preventDefault();
  };
  window.addEventListener("click", observe);
  link.click();
  window.removeEventListener("click", observe);
  return followed;
};

describe("asking before leaving a page with unsaved changes", () => {
  beforeEach(() => {
    // host element of dialogs, provided by index.html in the app
    const portal = document.createElement("div");
    portal.setAttribute("id", "portal");
    document.body.appendChild(portal);
  });

  afterEach(() => {
    document.getElementById("portal")?.remove();
  });

  it.each([
    ["a mailto link", "Write to support"],
    ["a tel link", "Call support"],
    ["a link to another site", "Documentation elsewhere"],
  ])("does not hold back %s; closing the page is confirmed by the browser instead", (_kind, name) => {
    renderPage();

    expect(clickPassesThrough(screen.getByRole("link", {name}))).toBe(true);

    expect(screen.queryByRole("dialog", {name: LEAVE_DIALOG})).not.toBeInTheDocument();
  });

  it.each([
    ["mailto", "Write to support"],
    ["tel", "Call support"],
  ])("keeps guarding the page after a %s link was opened", async (_kind, name) => {
    renderPage();

    clickPassesThrough(screen.getByRole("link", {name}));

    expect(closingIsHeldBack()).toBe(true);
    await userEvent.click(screen.getByRole("link", {name: "Other section"}));
    expect(await screen.findByRole("dialog", {name: LEAVE_DIALOG})).toBeInTheDocument();
  });

  it("keeps guarding the page after editing was continued", async () => {
    renderPage();

    await userEvent.click(screen.getByRole("link", {name: "Other section"}));
    await userEvent.click(within(await screen.findByRole("dialog", {name: LEAVE_DIALOG})).getByRole("button", {name: /^keep editing$/i}));
    await waitFor(() => expect(screen.queryByRole("dialog", {name: LEAVE_DIALOG})).not.toBeInTheDocument());

    expect(closingIsHeldBack()).toBe(true);
    await userEvent.click(screen.getByRole("link", {name: "Other section"}));
    expect(await screen.findByRole("dialog", {name: LEAVE_DIALOG})).toBeInTheDocument();
  });

  it("returns the focus to the link after editing was continued", async () => {
    renderPage();

    await userEvent.click(screen.getByRole("link", {name: "Other section"}));
    await userEvent.click(within(await screen.findByRole("dialog", {name: LEAVE_DIALOG})).getByRole("button", {name: /^keep editing$/i}));

    await waitFor(() => expect(screen.getByRole("link", {name: "Other section"})).toHaveFocus());
  });

  it("neither asks nor holds back closing the page without unsaved changes", async () => {
    renderPage(false);

    expect(closingIsHeldBack()).toBe(false);
    await userEvent.click(screen.getByRole("link", {name: "Other section"}));

    expect(await screen.findByRole("heading", {level: 1, name: "Other section"})).toBeInTheDocument();
    expect(screen.queryByRole("dialog", {name: LEAVE_DIALOG})).not.toBeInTheDocument();
  });
});
