import {screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Mock} from "vitest";
import {Provider} from "react-redux";
import {API} from "api";
import {ApiError} from "api/apiError";
import {render} from "testUtils";
import getTestStore from "utils/test/getTestStore";
import {AdminProviderDto, AdminProvidersDto} from "store/features/instanceSettings/types";
import {Providers} from "../Providers";

vi.mock("api", () => ({
  API: {
    getSettings: vi.fn(),
    getProviders: vi.fn(),
    setProviderEnabled: vi.fn(),
  },
}));

const google: AdminProviderDto = {id: "google", type: "GOOGLE", displayName: null, source: "DEPLOYMENT", enabled: true, status: "OK", current: true};
const companySso: AdminProviderDto = {
  id: "company-sso",
  type: "OIDC",
  displayName: "Company SSO",
  source: "DATABASE",
  enabled: true,
  status: "ERROR",
  statusMessage: "discovery document unreachable",
  current: false,
};

const providersResponse = (providers: AdminProviderDto[]): AdminProvidersDto => ({
  customProvidersAvailable: true,
  redirectUriBase: "https://scrumlr.example.com/api/login/",
  providers,
});

const renderProviders = () => {
  (API.getSettings as Mock).mockResolvedValue({settings: {anonymousLoginEnabled: true}});
  render(
    <Provider store={getTestStore({auth: {user: {id: "admin-id", name: "Admin", isAnonymous: false, instanceRole: "ADMIN"}, initializationSucceeded: true}})}>
      <Providers />
    </Provider>
  );
};

const rowOf = (name: string) => screen.getAllByRole("listitem").find((item) => within(item).queryByText(name) !== null)!;

describe("Sign-in providers section", () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it("loads the providers from the server when the section is opened", async () => {
    (API.getProviders as Mock).mockResolvedValue(providersResponse([google, companySso]));
    renderProviders();

    expect(screen.getByRole("heading", {level: 2, name: "Sign-in providers"})).toBeInTheDocument();
    expect(await screen.findByText("Google")).toBeInTheDocument();
    expect(screen.getByText("Company SSO")).toBeInTheDocument();
    expect(API.getProviders).toHaveBeenCalledTimes(1);
  });

  it("shows which providers are configured by the deployment", async () => {
    (API.getProviders as Mock).mockResolvedValue(providersResponse([google, companySso]));
    renderProviders();

    await screen.findByText("Google");
    expect(within(rowOf("Google")).getByText(/configured by deployment/i)).toBeInTheDocument();
    expect(within(rowOf("Company SSO")).queryByText(/configured by deployment/i)).not.toBeInTheDocument();
  });

  it("shows the status message of a provider with an error", async () => {
    (API.getProviders as Mock).mockResolvedValue(providersResponse([google, companySso]));
    renderProviders();

    await screen.findByText("Company SSO");
    expect(within(rowOf("Company SSO")).getByText(/discovery document unreachable/)).toBeInTheDocument();
  });

  it("marks only the provider the admin is signed in with", async () => {
    (API.getProviders as Mock).mockResolvedValue(providersResponse([google, companySso]));
    renderProviders();

    await screen.findByText("Google");
    expect(screen.getAllByText("You are signed in with this")).toHaveLength(1);
    expect(within(rowOf("Google")).getByText("You are signed in with this")).toBeInTheDocument();
  });

  it("offers no switches yet because providers are read-only", async () => {
    (API.getProviders as Mock).mockResolvedValue(providersResponse([google, companySso]));
    renderProviders();

    await screen.findByText("Google");
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
  });

  it("shows a loading indicator instead of the list while the providers are loading", () => {
    (API.getProviders as Mock).mockReturnValue(new Promise(() => {}));
    renderProviders();

    expect(screen.getByRole("status")).toBeInTheDocument();
    expect(screen.queryByText("Google")).not.toBeInTheDocument();
  });

  it("shows a load error and loads again on retry", async () => {
    (API.getProviders as Mock).mockRejectedValueOnce(new ApiError("unable to load auth providers", 500)).mockResolvedValueOnce(providersResponse([google]));
    renderProviders();

    expect(await screen.findByText(/couldn.t load settings/i)).toBeInTheDocument();
    expect(screen.queryByRole("listitem")).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", {name: /try again/i}));

    expect(await screen.findByText("Google")).toBeInTheDocument();
    await waitFor(() => expect(API.getProviders).toHaveBeenCalledTimes(2));
  });
});
