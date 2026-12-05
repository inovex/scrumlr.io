import {render, screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Mock} from "vitest";
import {Provider} from "react-redux";
import {I18nextProvider} from "react-i18next";
import {MemoryRouter, Route, Routes} from "react-router";
import {API} from "api";
import i18n from "i18nTest";
import getTestStore from "utils/test/getTestStore";
import {AdminProviderDto} from "store/features/instanceSettings/types";
import {Admin} from "../Admin";

vi.mock("api", () => ({
  API: {
    getSettings: vi.fn(),
    updateSettings: vi.fn(),
    getProviders: vi.fn(),
    getInstanceTemplates: vi.fn(),
    getInstanceAdmins: vi.fn(),
  },
}));

const provider = (overwrite: Partial<AdminProviderDto>): AdminProviderDto => ({
  id: "company-sso",
  type: "OIDC",
  displayName: "Company SSO",
  source: "DATABASE",
  enabled: true,
  status: "OK",
  current: false,
  ...overwrite,
});

const renderAdmin = (path: string, providers: AdminProviderDto[] = []) => {
  (API.getProviders as Mock).mockResolvedValue({customProvidersAvailable: true, redirectUriBase: "https://scrumlr.example.com/api/login/", providers});
  return render(
    <I18nextProvider i18n={i18n}>
      <Provider store={getTestStore({auth: {user: {id: "admin-id", name: "Admin", isAnonymous: false, instanceRole: "ADMIN"}, initializationSucceeded: true}})}>
        <MemoryRouter initialEntries={[path]}>
          <Routes>
            <Route path="/admin/*" element={<Admin />} />
            <Route path="/boards" element={<p>boards overview</p>} />
          </Routes>
        </MemoryRouter>
      </Provider>
    </I18nextProvider>
  );
};

const navigation = () => screen.getByRole("navigation", {name: "Administration"});
const breadcrumb = () => screen.getByRole("navigation", {name: "Breadcrumb"});
const navLink = (name: RegExp) => within(navigation()).getByRole("link", {name});
const providersLink = () => navLink(/^sign-in providers/i);

// text of the warning badge at the navigation entry of the sign-in providers
const PROBLEM = /problem/i;

describe("Admin page", () => {
  beforeEach(() => {
    (API.getSettings as Mock).mockResolvedValue({
      settings: {
        anonymousLoginEnabled: true,
        anonymousBoardCreationEnabled: true,
        anonymousJoinEnabled: true,
        anonymousCustomTemplatesEnabled: false,
        anonymousHistoryEnabled: false,
      },
    });
    (API.getInstanceTemplates as Mock).mockResolvedValue([]);
    (API.getInstanceAdmins as Mock).mockResolvedValue({admins: [{id: "admin-id", name: "Admin", accountType: "GOOGLE", current: true}]});
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  describe("navigation", () => {
    it("groups the sections into 'Sign-in & access' and 'Boards'", () => {
      renderAdmin("/admin/access");

      const signIn = within(navigation()).getByRole("group", {name: "Sign-in & access"});
      const signInLinks = within(signIn).getAllByRole("link");
      expect(signInLinks).toHaveLength(2);
      expect(signInLinks[0]).toHaveAccessibleName(/^sign-in providers/i);
      expect(signInLinks[1]).toHaveAccessibleName(/^anonymous access/i);

      const boards = within(navigation()).getByRole("group", {name: "Boards"});
      const boardLinks = within(boards).getAllByRole("link");
      expect(boardLinks).toHaveLength(2);
      expect(boardLinks[0]).toHaveAccessibleName(/^board defaults/i);
      expect(boardLinks[1]).toHaveAccessibleName(/^templates/i);
    });

    // the management group is shown since its first page exists
    it("lists the administrators, users & data and the audit log in the 'Management' group", () => {
      renderAdmin("/admin/access");

      const management = within(navigation()).getByRole("group", {name: "Management"});
      const managementLinks = within(management).getAllByRole("link");
      expect(managementLinks).toHaveLength(3);
      expect(managementLinks[0]).toHaveAccessibleName(/^administrators/i);
      expect(managementLinks[0]).toHaveAttribute("href", "/admin/administrators");
      expect(managementLinks[1]).toHaveAccessibleName(/^users & data/i);
      expect(managementLinks[1]).toHaveAttribute("href", "/admin/users");
      expect(managementLinks[2]).toHaveAccessibleName(/^audit log/i);
      expect(managementLinks[2]).toHaveAttribute("href", "/admin/audit");
    });

    it("keeps the address of the anonymous access section", () => {
      renderAdmin("/admin/access");

      expect(navLink(/^anonymous access/i)).toHaveAttribute("href", "/admin/access");
    });

    it("marks the current section in the navigation", () => {
      renderAdmin("/admin/access");

      expect(navLink(/^anonymous access/i)).toHaveAttribute("aria-current", "page");
      expect(providersLink()).not.toHaveAttribute("aria-current", "page");
    });

    it("uses links and no tabs, also as horizontal bar on small screens", () => {
      renderAdmin("/admin/access");

      expect(screen.queryByRole("tablist")).not.toBeInTheDocument();
      expect(screen.queryByRole("tab")).not.toBeInTheDocument();
    });

    it("opens the sign-in providers when the page is opened without a section", async () => {
      renderAdmin("/admin");

      expect(await screen.findByRole("heading", {level: 1, name: "Sign-in providers"})).toBeInTheDocument();
      expect(providersLink()).toHaveAttribute("aria-current", "page");
    });

    it("loads the sign-in providers only once when the page is opened without a section", async () => {
      renderAdmin("/admin");

      await screen.findByRole("heading", {level: 1, name: "Sign-in providers"});
      await waitFor(() => expect(API.getProviders).toHaveBeenCalled());
      expect(API.getProviders).toHaveBeenCalledTimes(1);
    });

    it("switches to the sign-in providers section via the navigation", async () => {
      renderAdmin("/admin/access");

      await userEvent.click(providersLink());

      expect(await screen.findByRole("heading", {level: 1, name: "Sign-in providers"})).toBeInTheDocument();
      expect(providersLink()).toHaveAttribute("aria-current", "page");
    });

    it.each([
      ["/admin/access", "Anonymous access"],
      ["/admin/providers", "Sign-in providers"],
      ["/admin/board-defaults", "Board defaults"],
      ["/admin/templates", "Templates"],
      ["/admin/administrators", "Administrators"],
      ["/admin/administrators/new", "Add administrator"],
    ])("opens the section %s via its address with exactly one top level heading", async (path, title) => {
      renderAdmin(path);

      expect(await screen.findByRole("heading", {level: 1, name: title})).toBeInTheDocument();
      expect(screen.getAllByRole("heading", {level: 1})).toHaveLength(1);
    });

    it("moves the focus to the heading of the section opened via the navigation", async () => {
      renderAdmin("/admin/access");

      await userEvent.click(navLink(/^board defaults/i));

      const heading = await screen.findByRole("heading", {level: 1, name: "Board defaults"});
      await waitFor(() => expect(heading).toHaveFocus());
    });
  });

  describe("warning at the sign-in providers", () => {
    it("is shown in any section when an enabled provider does not work", async () => {
      renderAdmin("/admin/board-defaults", [provider({status: "ERROR", statusMessage: "discovery document unreachable"})]);

      expect(await within(providersLink()).findByText(PROBLEM)).toBeInTheDocument();
      expect(providersLink()).toHaveAccessibleName(PROBLEM);
    });

    it("is not shown when all enabled providers work", async () => {
      renderAdmin("/admin/board-defaults", [provider({status: "OK"})]);

      await waitFor(() => expect(API.getProviders).toHaveBeenCalled());
      await screen.findByRole("heading", {level: 1, name: "Board defaults"});
      expect(within(providersLink()).queryByText(PROBLEM)).not.toBeInTheDocument();
    });

    it("is not shown when only a disabled provider does not work", async () => {
      renderAdmin("/admin/board-defaults", [provider({enabled: false, status: "ERROR", statusMessage: "discovery document unreachable"})]);

      await waitFor(() => expect(API.getProviders).toHaveBeenCalled());
      await screen.findByRole("heading", {level: 1, name: "Board defaults"});
      expect(within(providersLink()).queryByText(PROBLEM)).not.toBeInTheDocument();
    });
  });

  describe("top bar", () => {
    it("shows a breadcrumb with the current section as current page", async () => {
      renderAdmin("/admin/access");

      await screen.findByRole("heading", {level: 1, name: "Anonymous access"});
      expect(within(breadcrumb()).getByText("Administration")).toBeInTheDocument();
      const current = breadcrumb().querySelector('[aria-current="page"]');
      expect(current).toHaveTextContent("Anonymous access");
    });

    it("updates the breadcrumb when another section is opened", async () => {
      renderAdmin("/admin/access");

      await userEvent.click(providersLink());

      await screen.findByRole("heading", {level: 1, name: "Sign-in providers"});
      expect(breadcrumb().querySelector('[aria-current="page"]')).toHaveTextContent("Sign-in providers");
    });

    it("is not a heading, so the section title stays the only top level heading", async () => {
      renderAdmin("/admin/access");

      await screen.findByRole("heading", {level: 1, name: "Anonymous access"});
      expect(within(breadcrumb()).queryByRole("heading")).not.toBeInTheDocument();
    });

    it("offers a way back to the boards overview", () => {
      renderAdmin("/admin/access");

      expect(screen.getByRole("link", {name: /back to boards/i})).toHaveAttribute("href", "/boards");
    });
  });
});
