import {render, screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Mock} from "vitest";
import {Provider} from "react-redux";
import {I18nextProvider} from "react-i18next";
import {MemoryRouter, Route, Routes} from "react-router";
import {API} from "api";
import {ApiError} from "api/apiError";
import i18n from "i18nTest";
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

// the portal around the dialog has an unnamed dialog role of its own, so the confirmation is found by its title
const confirmationDialog = () => screen.getByRole("dialog", {name: /delete this template for everyone/i});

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

    it("offers to create a template", async () => {
      renderTemplatesSection();

      await screen.findByText("Team Retro");
      expect(screen.getByRole("button", {name: /new template/i})).toBeInTheDocument();
    });

    it("shows an empty state with an action to create a template when there are no instance templates", async () => {
      (API.getInstanceTemplates as Mock).mockResolvedValue([]);
      renderTemplatesSection();

      expect(await screen.findByText(/no recommended templates/i)).toBeInTheDocument();
      expect(screen.getByRole("button", {name: /new template/i})).toBeInTheDocument();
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
    it("asks for confirmation before deleting a template", async () => {
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /delete team retro/i}));

      expect(screen.getByRole("dialog", {name: /delete this template for everyone/i})).toBeInTheDocument();
      expect(API.deleteInstanceTemplate).not.toHaveBeenCalled();
    });

    it("deletes the template after confirming and removes it from the list", async () => {
      (API.deleteInstanceTemplate as Mock).mockResolvedValue(undefined);
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /delete team retro/i}));
      await userEvent.click(within(confirmationDialog()).getByRole("button", {name: "Yes"}));

      expect(API.deleteInstanceTemplate).toHaveBeenCalledWith(TEAM_RETRO.template.id);
      await waitFor(() => expect(screen.queryByText("Team Retro")).not.toBeInTheDocument());
      expect(screen.getByText("Lean Coffee")).toBeInTheDocument();
    });

    it("keeps the template when deleting is declined", async () => {
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /delete team retro/i}));
      await userEvent.click(within(confirmationDialog()).getByRole("button", {name: "No"}));

      expect(API.deleteInstanceTemplate).not.toHaveBeenCalled();
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(screen.getByText("Team Retro")).toBeInTheDocument();
    });

    it("keeps the template in the list when deleting fails", async () => {
      (API.deleteInstanceTemplate as Mock).mockRejectedValue(new ApiError("unable to delete instance template", 500));
      renderTemplatesSection();

      await userEvent.click(await screen.findByRole("button", {name: /delete team retro/i}));
      await userEvent.click(within(confirmationDialog()).getByRole("button", {name: "Yes"}));

      await waitFor(() => expect(API.deleteInstanceTemplate).toHaveBeenCalled());
      expect(screen.getByText("Team Retro")).toBeInTheDocument();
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
