interface GoogleCredentialResponse {
  credential: string;
}

export interface GoogleIdentityClient {
  initialize: (config: {
    client_id: string;
    callback: (response: GoogleCredentialResponse) => void;
    auto_select?: boolean;
    use_fedcm_for_button?: boolean;
  }) => void;
  prompt: () => void;
  renderButton?: (
    parent: HTMLElement,
    options: Record<string, unknown>,
  ) => void;
  disableAutoSelect?: () => void;
}

interface GoogleIdentityWindow extends Window {
  google?: {
    accounts?: {
      id?: GoogleIdentityClient;
    };
  };
}

/** Returns the loaded Google Identity Services client on window, if available. */
export function getGoogleIdentityClient(): GoogleIdentityClient | undefined {
  if (typeof window === "undefined") {
    return undefined;
  }
  return (window as GoogleIdentityWindow).google?.accounts?.id;
}

/** Disables Google Identity Services auto-select on logout or session expiry. */
export function disableGoogleAutoSelect(): void {
  getGoogleIdentityClient()?.disableAutoSelect?.();
}
