import {screen, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Provider} from "react-redux";
import {Auth} from "utils/auth";
import {LoginProviders} from "components/LoginProviders";
import {render} from "testUtils";
import getTestStore from "utils/test/getTestStore";
import getTestApplicationState from "utils/test/getTestApplicationState";
import {LoginProvider} from "store/features/view/types";

const GOOGLE: LoginProvider = {id: "google", type: "GOOGLE"};
const GITHUB: LoginProvider = {id: "github", type: "GITHUB"};
const MICROSOFT: LoginProvider = {id: "microsoft", type: "MICROSOFT"};
const DEPLOYMENT_OIDC: LoginProvider = {id: "oidc", type: "OIDC"};
const ACME_SSO: LoginProvider = {id: "acme-sso", type: "OIDC", displayName: "ACME SSO"};
const PARTNER_LOGIN: LoginProvider = {id: "partner", type: "OIDC", displayName: "Partner Login"};

// `enabledAuthProvider` is the legacy list of the server; the buttons come from `loginProviders` only
const renderLoginProviders = (loginProviders: LoginProvider[], enabledAuthProvider: string[] = []) =>
  render(
    <Provider store={getTestStore({view: {...getTestApplicationState().view, loginProviders, enabledAuthProvider}})}>
      <LoginProviders originURL="https://scrumlr.example.com/boards" />
    </Provider>
  );

describe("LoginProviders", () => {
  let signIn: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    signIn = vi.spyOn(Auth, "signInWithAuthProvider").mockResolvedValue(undefined);
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("renders nothing without login providers", () => {
    const {container} = renderLoginProviders([]);

    expect(container).toBeEmptyDOMElement();
  });

  it("renders nothing when only the legacy provider list is filled", () => {
    renderLoginProviders([], ["GOOGLE"]);

    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("renders one button per login provider", () => {
    renderLoginProviders([GOOGLE, GITHUB, DEPLOYMENT_OIDC, ACME_SSO]);

    expect(screen.getAllByRole("button")).toHaveLength(4);
  });

  it.each([
    [GOOGLE, /sign in with google/i],
    [GITHUB, /sign in with github/i],
    [MICROSOFT, /sign in with microsoft/i],
    [DEPLOYMENT_OIDC, /sign in with openid connect/i],
  ])("labels the known provider type of %j", (provider, name) => {
    renderLoginProviders([provider]);

    expect(screen.getByRole("button", {name})).toBeInTheDocument();
  });

  it("labels a custom OpenID Connect provider with its display name as visible text", () => {
    renderLoginProviders([ACME_SSO]);

    const button = screen.getByRole("button", {name: /sign in with acme sso/i});
    expect(within(button).getByText(/acme sso/i)).toBeInTheDocument();
  });

  it("shows the display name of a custom provider as visible text even when it is not the first provider", () => {
    renderLoginProviders([GOOGLE, ACME_SSO]);

    const button = screen.getByRole("button", {name: /acme sso/i});
    expect(within(button).getByText(/acme sso/i)).toBeInTheDocument();
  });

  it("keeps two custom OpenID Connect providers distinguishable", () => {
    renderLoginProviders([GOOGLE, ACME_SSO, PARTNER_LOGIN]);

    const acme = screen.getByRole("button", {name: /acme sso/i});
    const partner = screen.getByRole("button", {name: /partner login/i});
    expect(acme).not.toBe(partner);
    expect(within(acme).getByText(/acme sso/i)).toBeInTheDocument();
    expect(within(partner).getByText(/partner login/i)).toBeInTheDocument();
    expect(within(acme).queryByText(/partner login/i)).not.toBeInTheDocument();
  });

  it("does not drop a provider of an unknown type but labels it with its display name", () => {
    renderLoginProviders([{id: "corp", type: "SAML", displayName: "Corp Login"}]);

    expect(screen.getByRole("button", {name: /corp login/i})).toBeInTheDocument();
  });

  it.each([
    [GOOGLE, /sign in with google/i, "google"],
    [DEPLOYMENT_OIDC, /sign in with openid connect/i, "oidc"],
    [ACME_SSO, /acme sso/i, "acme-sso"],
  ])("signs in with the id of the provider %j", async (provider, name, expectedId) => {
    renderLoginProviders([provider]);

    await userEvent.click(screen.getByRole("button", {name}));

    expect(signIn).toHaveBeenCalledWith(expectedId, "https://scrumlr.example.com/boards");
  });

  it("signs in with the clicked one of two custom providers", async () => {
    renderLoginProviders([GOOGLE, ACME_SSO, PARTNER_LOGIN]);

    await userEvent.click(screen.getByRole("button", {name: /partner login/i}));

    expect(signIn).toHaveBeenCalledTimes(1);
    expect(signIn).toHaveBeenCalledWith("partner", expect.anything());
  });

  it("encodes the provider id for the login URL path", async () => {
    renderLoginProviders([{id: "acme sso/eu", type: "OIDC", displayName: "ACME EU"}]);

    await userEvent.click(screen.getByRole("button", {name: /acme eu/i}));

    expect(signIn).toHaveBeenCalledWith("acme%20sso%2Feu", expect.anything());
  });
});
