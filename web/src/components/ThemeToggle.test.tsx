import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { useThemeStore } from "@/stores/useThemeStore";
import { ThemeToggle } from "./ThemeToggle";

describe("ThemeToggle", () => {
  beforeEach(() => {
    localStorage.clear();
    document.documentElement.removeAttribute("data-theme");
    document.documentElement.removeAttribute("data-theme-transition");
    document.documentElement.classList.remove("theme-switching");
    useThemeStore.setState({ preference: "light", resolvedTheme: "light" });
  });

  it("opens a popover menu in compact mode and switches between Light, Dark, and System", () => {
    render(<ThemeToggle />);

    const trigger = screen.getByRole("button", { name: /theme: light/i });
    fireEvent.click(trigger);

    const darkOption = screen.getByRole("menuitemradio", { name: /^dark$/i });
    expect(darkOption).toBeInTheDocument();

    fireEvent.click(darkOption);
    expect(useThemeStore.getState().preference).toBe("dark");
    expect(document.documentElement.dataset.theme).toBe("dark");
    expect(
      screen.queryByRole("menuitemradio", { name: /^dark$/i }),
    ).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: /theme: dark/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /system/i }));
    expect(useThemeStore.getState().preference).toBe("system");
  });

  it("renders segmented 3-way control in Settings and updates aria-pressed state", () => {
    render(<ThemeToggle variant="segmented" />);

    const lightBtn = screen.getByRole("button", { name: "Light" });
    const darkBtn = screen.getByRole("button", { name: "Dark" });
    const systemBtn = screen.getByRole("button", { name: "System" });

    expect(lightBtn).toHaveAttribute("aria-pressed", "true");
    expect(darkBtn).toHaveAttribute("aria-pressed", "false");

    fireEvent.click(darkBtn, { clientX: 240, clientY: 120 });
    expect(useThemeStore.getState().preference).toBe("dark");
    expect(darkBtn).toHaveAttribute("aria-pressed", "true");
    expect(lightBtn).toHaveAttribute("aria-pressed", "false");

    fireEvent.click(systemBtn);
    expect(useThemeStore.getState().preference).toBe("system");
    expect(systemBtn).toHaveAttribute("aria-pressed", "true");
  });
});
