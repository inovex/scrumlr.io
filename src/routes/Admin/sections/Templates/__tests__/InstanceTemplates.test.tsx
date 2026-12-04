import {render, screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Mock} from "vitest";
import {Provider} from "react-redux";
import {I18nextProvider} from "react-i18next";
import {MemoryRouter, Route, Routes} from "react-router";
import {API} from "api";
import {ApiError} from "api/apiError";
import i18n from "i18nTest";
import {Toast} from "utils/Toast";
import getTestStore from "utils/test/getTestStore";
import {InstanceTemplateRequest} from "store/features/instanceSettings/types";
import {instanceTemplate, LEAN_COFFEE, loadTemplateTranslations, TEAM_RETRO} from "store/features/templates/__tests__/instanceTemplateFixtures";
import {Admin} from "../../../Admin";

vi.mock("api", () => ({
  API: {
    getSettings: vi.fn(),
    updateSettings: vi.fn(),
    getProviders: vi.fn(),
    getRecommendedTemplates: vi.fn(),
    getInstanceTemplates: vi.fn(),
    createInstanceTemplate: vi.fn(),
    updateInstanceTemplate: vi.fn(),
    deleteInstanceTemplate: vi.fn(),
  },
}));
vi.mock("utils/Toast", () => ({Toast: {error: vi.fn(), success: vi.fn(), info: vi.fn()}}));

const NOT_TRANSLATED_HINT = /no longer translated/i;
// raw keys of the templates namespace must never be shown or saved as text
const RAW_KEY = /template\.[a-z0-9_]+\./i;

// seeded template whose columns have descriptions, one of them with an intentionally empty translation
const LEAN_COFFEE_WITH_DESCRIPTIONS = {
  ...LEAN_COFFEE,
  columns: LEAN_COFFEE.columns.map((column, index) => ({
    ...column,
    description: index === 0 ? "template.lean_coffee.column.lean_coffee.description" : "template.lean_coffee.column.actions.description",
  })),
};

const renderTemplatesSection = (path = "/admin/templates") => {
  const store = getTestStore({auth: {user: {id: "admin-id", name: "Admin", isAnonymous: false, instanceRole: "ADMIN"}, initializationSucceeded: true}});
  render(
    <I18nextProvider i18n={i18n}>
      <Provider store={store}>
        <MemoryRouter initialEntries={[path]}>
          <Routes>
            <Route path="/admin/*" element={<Admin />} />
          </Routes>
        </MemoryRouter>
      </Provider>
    </I18nextProvider>
  );
  return store;
};

// the portal around the dialog has an unnamed dialog role of its own, so the confirmation is found by its title, which names the template
const DELETE_TEAM_RETRO_DIALOG = /delete .*team retro.*\?/i;
const confirmationDialog = () => screen.getByRole("dialog", {name: DELETE_TEAM_RETRO_DIALOG});
const confirmDelete = () => userEvent.click(within(confirmationDialog()).getByRole("button", {name: /^delete template$/i}));
const cancelDelete = () => userEvent.click(within(confirmationDialog()).getByRole("button", {name: /^cancel$/i}));

// a template is shown as a row (table row or list item) of the list
const templateRow = (name: string) => {
  const row = [...screen.queryAllByRole("row"), ...screen.queryAllByRole("listitem")].find((candidate) => within(candidate).queryByText(name, {exact: true}));
  if (!row) throw new Error(`no row for ${name}`);
  return row;
};

const liveRegion = () => document.querySelector('[aria-live="polite"]');
const breadcrumb = () => screen.getByRole("navigation", {name: "Breadcrumb"});

const nameInput = () => screen.getByPlaceholderText("Name") as HTMLInputElement;

// the request body of the single create/update call
const sentRequest = (fn: unknown, argumentIndex: number) => {
  expect(fn).toHaveBeenCalledTimes(1);
  return (fn as Mock).mock.calls[0][argumentIndex] as InstanceTemplateRequest;
};

describe("Templates section of the administration", () => {
  beforeAll(() => {
    loadTemplateTranslations();
  });

  beforeEach(() => {
    // host element of dialogs, provided by index.html in the app
    const portal = document.createElement("div");
    portal.setAttribute("id", "portal");
    document.body.appendChild(portal);
    // other sections are not part of these tests, but the page may load the settings
    (API.getSettings as Mock).mockResolvedValue({settings: {}});
    // the navigation of the page loads the providers to warn about providers that don't work
    (API.getProviders as Mock).mockResolvedValue({customProvidersAvailable: true, redirectUriBase: "https://scrumlr.example.com/api/login/", providers: []});
    (API.getInstanceTemplates as Mock).mockResolvedValue([LEAN_COFFEE, TEAM_RETRO]);
    (API.getRecommendedTemplates as Mock).mockResolvedValue([LEAN_COFFEE, TEAM_RETRO]);
  });

  afterEach(() => {
    vi.clearAllMocks();
    document.getElementById("portal")?.remove();
  });

  describe("list", () => {
    it("lists the instance templates with translated names of seeded templates and plain names of own templates", async () => {
      renderTemplatesSection();

      expect(await screen.findByText("Lean Coffee")).toBeInTheDocument();
      expect(screen.getByText("Team Retro")).toBeInTheDocument();
      expect(screen.queryByText("template.lean_coffee.name")).not.toBeInTheDocument();
      expect(API.getInstanceTemplates).toHaveBeenCalled();
    });

    it("shows each template as a row with its name, number of columns and whether it is translated automatically", async () => {
      renderTemplatesSection();

      await screen.findByText("Lean Coffee");
      const seeded = templateRow("Lean Coffee");
      expect(seeded).toHaveTextContent(/2 columns/i);
      expect(within(seeded).getByText("Translated automatically")).toBeInTheDocument();

      const own = templateRow("Team Retro");
      expect(own).toHaveTextContent(/2 columns/i);
      expect(within(own).queryByText("Translated automatically")).not.toBeInTheDocument();
    });

    it("offers visible 'Edit' and 'Delete' buttons in each row that name the template for screen readers", async () => {
      renderTemplatesSection();

      await screen.findByText("Team Retro");
      const row = templateRow("Team Retro");
      const edit = within(row).getByRole("button", {name: /^edit team retro$/i});
      const remove = within(row).getByRole("button", {name: /^delete team retro$/i});
      expect(edit).toHaveTextContent(/^edit$/i);
      expect(remove).toHaveTextContent(/^delete$/i);
    });

    it("offers to create a template", async () => {
      renderTemplatesSection();

      await screen.findByText("Team Retro");
      expect(screen.getByRole("button", {name: /new template/i})).toBeInTheDocument();
    });

    it("shows an empty state with exactly one action, which creates a template, when there are no instance templates", async () => {
      (API.getInstanceTemplates as Mock).mockResolvedValue([]);
      renderTemplatesSection();

      expect(await screen.findByText(/no recommended templates/i)).toBeInTheDocument();
      const actions = screen.getAllByRole("button", {name: /new template/i});
      expect(actions).toHaveLength(1);

      await userEvent.click(actions[0]);

      expect(await screen.findByRole("heading", {level: 1, name: "New template"})).toBeInTheDocument();
    });

    it("shows a load error and loads again on retry", async () => {
      (API.getInstanceTemplates as Mock).mockRejectedValueOnce(new ApiError("unable to load instance templates", 500));
      renderTemplatesSection();

      expect(await screen.findByText(/couldn.t load/i)).toBeInTheDocument();
      expect(screen.queryByText("Team Retro")).not.toBeInTheDocument();

      await userEvent.click(screen.getByRole("button", {name: /try again/i}));

      expect(await screen.findByText("Team Retro")).toBeInTheDocument();
    });
  });

  describe("delete", () => {
    it("asks for confirmation naming the template before deleting it", async () => {
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /delete team retro/i}));

      const dialog = confirmationDialog();
      expect(dialog).toHaveTextContent(/existing boards/i);
      expect(within(dialog).getByRole("button", {name: /^cancel$/i})).toBeInTheDocument();
      expect(within(dialog).getByRole("button", {name: /^delete template$/i})).toBeInTheDocument();
      expect(within(dialog).queryByRole("button", {name: /^yes$/i})).not.toBeInTheDocument();
      expect(API.deleteInstanceTemplate).not.toHaveBeenCalled();
    });

    // the danger color is defined in the stylesheet for the modifier class of the dialog button only
    it("shows the confirmation of deleting in the danger color", async () => {
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /delete team retro/i}));

      expect(within(confirmationDialog()).getByRole("button", {name: /^delete template$/i})).toHaveClass("confirmation-dialog__button--danger");
      expect(within(confirmationDialog()).getByRole("button", {name: /^cancel$/i})).not.toHaveClass("confirmation-dialog__button--danger");
    });

    it("deletes the template after confirming, removes it from the list and announces it without a toast", async () => {
      (API.deleteInstanceTemplate as Mock).mockResolvedValue(undefined);
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /delete team retro/i}));
      await confirmDelete();

      expect(API.deleteInstanceTemplate).toHaveBeenCalledWith(TEAM_RETRO.template.id);
      await waitFor(() => expect(screen.queryByText("Team Retro")).not.toBeInTheDocument());
      expect(screen.getByText("Lean Coffee")).toBeInTheDocument();
      await waitFor(() => expect(liveRegion()).toHaveTextContent(/team retro/i));
      expect(liveRegion()).toHaveTextContent(/deleted/i);
      expect(Toast.success).not.toHaveBeenCalled();
    });

    it("moves the focus to the list or the page heading after deleting", async () => {
      (API.deleteInstanceTemplate as Mock).mockResolvedValue(undefined);
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /delete team retro/i}));
      await confirmDelete();

      await waitFor(() => expect(screen.queryByText("Team Retro")).not.toBeInTheDocument());
      await waitFor(() => {
        const focused = document.activeElement as HTMLElement;
        const heading = screen.getByRole("heading", {level: 1, name: "Templates"});
        const list = screen.queryByRole("table") ?? screen.queryByRole("list");
        expect(focused === heading || focused === list).toBe(true);
      });
    });

    it("keeps the template and returns the focus to its delete button when deleting is cancelled", async () => {
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /delete team retro/i}));
      await cancelDelete();

      expect(API.deleteInstanceTemplate).not.toHaveBeenCalled();
      await waitFor(() => expect(screen.queryByRole("dialog", {name: DELETE_TEAM_RETRO_DIALOG})).not.toBeInTheDocument());
      expect(screen.getByText("Team Retro")).toBeInTheDocument();
      expect(screen.getByRole("button", {name: /delete team retro/i})).toHaveFocus();
    });

    it("keeps the template in the list and explains the error on the page instead of a toast when deleting fails", async () => {
      (API.deleteInstanceTemplate as Mock).mockRejectedValue(new ApiError("unable to delete instance template", 500));
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /delete team retro/i}));
      await confirmDelete();

      await waitFor(() => expect(API.deleteInstanceTemplate).toHaveBeenCalled());
      expect(await screen.findByText(/couldn.t delete the template/i)).toBeInTheDocument();
      expect(screen.getByText("Team Retro")).toBeInTheDocument();
      expect(liveRegion()).toHaveTextContent(/couldn.t delete the template/i);
      // the error is also shown visibly on the page, not only announced
      const visibleMessage = screen.getByText("Couldn't delete “Team Retro”. Please try again.");
      expect(liveRegion()).not.toContainElement(visibleMessage);
      expect(visibleMessage).toBeVisible();
      expect(Toast.error).not.toHaveBeenCalled();
    });
  });

  describe("editor", () => {
    it("creates an instance template with the entered name and returns to the list", async () => {
      (API.createInstanceTemplate as Mock).mockResolvedValue(instanceTemplate("new-template-id", "Kick-off", ["Goals", "Risks"]));
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /new template/i}));
      expect(nameInput()).toHaveValue("");
      await userEvent.type(nameInput(), "Kick-off");
      await userEvent.click(screen.getByRole("button", {name: "Create template"}));

      const body = sentRequest(API.createInstanceTemplate, 0);
      expect(body.template).toEqual({name: "Kick-off", description: ""});
      expect(body.columns.length).toBeGreaterThan(0);
      expect(await screen.findByText("Kick-off")).toBeInTheDocument();
      expect(screen.getByRole("heading", {level: 1, name: "Templates"})).toBeInTheDocument();
    });

    it("opens a seeded template with its translated texts and warns that edited texts are no longer translated", async () => {
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /edit lean coffee/i}));

      await waitFor(() => expect(nameInput()).toHaveValue("Lean Coffee"));
      expect(screen.getByText(NOT_TRANSLATED_HINT)).toBeInTheDocument();
      expect(screen.queryByDisplayValue("template.lean_coffee.column.lean_coffee.name")).not.toBeInTheDocument();
    });

    it("does not warn about translations for templates with own texts", async () => {
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /edit team retro/i}));

      await waitFor(() => expect(nameInput()).toHaveValue("Team Retro"));
      expect(screen.queryByText(NOT_TRANSLATED_HINT)).not.toBeInTheDocument();
    });

    it("opens an instance template in the editor when its address is opened directly", async () => {
      renderTemplatesSection(`/admin/templates/${TEAM_RETRO.template.id}`);

      await waitFor(() => expect(nameInput()).toHaveValue("Team Retro"));
    });

    it("saves an edited instance template completely and returns to the list", async () => {
      (API.updateInstanceTemplate as Mock).mockResolvedValue(instanceTemplate(TEAM_RETRO.template.id, "Team Retro 2", ["Went well", "To improve"], "Our own format"));
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /edit team retro/i}));
      await waitFor(() => expect(nameInput()).toHaveValue("Team Retro"));
      await userEvent.clear(nameInput());
      await userEvent.type(nameInput(), "Team Retro 2");
      await userEvent.click(screen.getByRole("button", {name: "Save"}));

      expect((API.updateInstanceTemplate as Mock).mock.calls[0]?.[0]).toBe(TEAM_RETRO.template.id);
      const body = sentRequest(API.updateInstanceTemplate, 1);
      expect(body.template).toEqual({name: "Team Retro 2", description: "Our own format"});
      expect(body.columns.map((column) => column.name)).toEqual(["Went well", "To improve"]);
      expect(await screen.findByText("Team Retro 2")).toBeInTheDocument();
      expect(screen.getByRole("heading", {level: 1, name: "Templates"})).toBeInTheDocument();
    });

    it("saves a seeded template with its translated texts", async () => {
      (API.updateInstanceTemplate as Mock).mockResolvedValue(instanceTemplate(LEAN_COFFEE.template.id, "Lean Coffee", ["Lean Coffee", "Actions"]));
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /edit lean coffee/i}));
      await waitFor(() => expect(nameInput()).toHaveValue("Lean Coffee"));
      await userEvent.click(screen.getByRole("button", {name: "Save"}));

      const body = sentRequest(API.updateInstanceTemplate, 1);
      expect(body.template.name).toBe("Lean Coffee");
      expect(body.columns.map((column) => column.name)).toEqual(["Lean Coffee", "Actions"]);
    });

    it("shows the editor of a template below the breadcrumb 'Administration / Templates / Edit template'", async () => {
      renderTemplatesSection(`/admin/templates/${TEAM_RETRO.template.id}`);

      await waitFor(() => expect(nameInput()).toHaveValue("Team Retro"));
      const crumbs = within(breadcrumb()).getAllByRole("listitem");
      expect(crumbs.map((crumb) => crumb.textContent)).toEqual(["Administration", "Templates", "Edit template"]);
      expect(within(breadcrumb()).getByText("Edit template")).toHaveAttribute("aria-current", "page");
      expect(screen.getByRole("heading", {level: 1, name: "Edit template"})).toBeInTheDocument();
    });

    it("never shows a key of the translations in the editor of a seeded template, also for columns with an empty translation", async () => {
      (API.getInstanceTemplates as Mock).mockResolvedValue([LEAN_COFFEE_WITH_DESCRIPTIONS, TEAM_RETRO]);
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /edit lean coffee/i}));
      await waitFor(() => expect(nameInput()).toHaveValue("Lean Coffee"));

      expect(screen.queryByText(RAW_KEY)).not.toBeInTheDocument();
      expect(screen.queryByDisplayValue(RAW_KEY)).not.toBeInTheDocument();
      expect(document.body.textContent).not.toMatch(RAW_KEY);
    });

    it("never saves a key of the translations as text of a seeded template", async () => {
      (API.getInstanceTemplates as Mock).mockResolvedValue([LEAN_COFFEE_WITH_DESCRIPTIONS, TEAM_RETRO]);
      (API.updateInstanceTemplate as Mock).mockResolvedValue(instanceTemplate(LEAN_COFFEE.template.id, "Lean Coffee", ["Lean Coffee", "Actions"]));
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /edit lean coffee/i}));
      await waitFor(() => expect(nameInput()).toHaveValue("Lean Coffee"));
      await userEvent.click(screen.getByRole("button", {name: "Save"}));

      const body = sentRequest(API.updateInstanceTemplate, 1);
      expect(body.columns.map((column) => column.description)).toEqual(["Collect topics, ideas, and questions.", ""]);
      const texts = [body.template.name, body.template.description, ...body.columns.flatMap((column) => [column.name, column.description])];
      texts.forEach((text) => expect(text).not.toMatch(RAW_KEY));
    });

    it("stays in the editor and explains the error on the page instead of a toast when saving fails", async () => {
      (API.updateInstanceTemplate as Mock).mockRejectedValue(new ApiError("unable to update instance template", 500));
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /edit team retro/i}));
      await waitFor(() => expect(nameInput()).toHaveValue("Team Retro"));
      await userEvent.click(screen.getByRole("button", {name: "Save"}));

      expect(await screen.findByText(/couldn.t save the template/i)).toBeInTheDocument();
      expect(screen.getByRole("heading", {level: 1, name: "Edit template"})).toBeInTheDocument();
      expect(nameInput()).toHaveValue("Team Retro");
      expect(Toast.error).not.toHaveBeenCalled();
    });

    it("returns to the list without saving on cancel", async () => {
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /edit team retro/i}));
      await waitFor(() => expect(nameInput()).toHaveValue("Team Retro"));
      await userEvent.click(screen.getByRole("button", {name: "Cancel"}));

      expect(await screen.findByRole("button", {name: /new template/i})).toBeInTheDocument();
      expect(API.updateInstanceTemplate).not.toHaveBeenCalled();
      expect(API.createInstanceTemplate).not.toHaveBeenCalled();
    });
  });
});
