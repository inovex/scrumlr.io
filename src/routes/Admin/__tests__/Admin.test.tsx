import {render, screen, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Mock} from "vitest";
import {Provider} from "react-redux";
import {I18nextProvider} from "react-i18next";
import {MemoryRouter, Route, Routes} from "react-router";
import {API} from "api";
import i18n from "i18nTest";
import getTestStore from "utils/test/getTestStore";
import {Admin} from "../Admin";

vi.mock("api", () => ({
  API: {
    getSettings: vi.fn(),
    updateSettings: vi.fn(),
    getProviders: vi.fn(),
    getInstanceTemplates: vi.fn(),
  },
}));

const renderAdmin = (path: string) =>
  render(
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

const navigation = () => screen.getByRole("navigation", {name: "Administration"});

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
    (API.getProviders as Mock).mockResolvedValue({customProvidersAvailable: false, redirectUriBase: "https://scrumlr.example.com/api/login/", providers: []});
    (API.getInstanceTemplates as Mock).mockResolvedValue([]);
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it("shows the page title and a navigation with all four sections", () => {
    renderAdmin("/admin/access");

    expect(screen.getAllByText("Administration").length).toBeGreaterThan(0);
    const nav = navigation();
    expect(within(nav).getByRole("link", {name: /^access/i})).toBeInTheDocument();
    expect(within(nav).getByRole("link", {name: /^sign-in providers/i})).toBeInTheDocument();
    expect(within(nav).getByRole("link", {name: /^board defaults/i})).toBeInTheDocument();
    expect(within(nav).getByRole("link", {name: /^templates/i})).toBeInTheDocument();
  });

  it("opens the access section when the page is opened without a section", async () => {
    renderAdmin("/admin");

    expect(await screen.findByRole("heading", {level: 2, name: "Access"})).toBeInTheDocument();
  });

  it("marks the current section in the navigation", () => {
    renderAdmin("/admin/access");

    const nav = navigation();
    expect(within(nav).getByRole("link", {name: /^access/i})).toHaveAttribute("aria-current", "page");
    expect(within(nav).getByRole("link", {name: /^sign-in providers/i})).not.toHaveAttribute("aria-current", "page");
  });

  it("switches to the sign-in providers section via the navigation", async () => {
    renderAdmin("/admin/access");

    await userEvent.click(within(navigation()).getByRole("link", {name: /^sign-in providers/i}));

    expect(await screen.findByRole("heading", {level: 2, name: "Sign-in providers"})).toBeInTheDocument();
    expect(within(navigation()).getByRole("link", {name: /^sign-in providers/i})).toHaveAttribute("aria-current", "page");
  });

  it.each([
    ["/admin/board-defaults", "Board defaults"],
    ["/admin/templates", "Templates"],
  ])("opens the section %s via its address", async (path, title) => {
    renderAdmin(path);

    expect(await screen.findByRole("heading", {level: 2, name: title})).toBeInTheDocument();
  });

  it("offers a way back to the boards overview", () => {
    renderAdmin("/admin/access");

    expect(screen.getByRole("link", {name: /back to boards/i})).toHaveAttribute("href", "/boards");
  });
});
