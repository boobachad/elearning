import { describe, expect, it } from "vitest";
import {
  formatAccountStatus,
  formatAuditOutcome,
  formatBytes,
  formatEnumLabel,
  formatGroupType,
  formatLifecycleState,
  formatRole,
  formatUploadLimit,
  pluralize,
} from "./format";

describe("format utilities", () => {
  it("formats byte counts across B, KB, and MB ranges", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(512)).toBe("512 B");
    expect(formatBytes(1024)).toBe("1.0 KB");
    expect(formatBytes(1536)).toBe("1.5 KB");
    expect(formatBytes(1024 * 1024)).toBe("1.0 MB");
    expect(formatBytes(2.5 * 1024 * 1024)).toBe("2.5 MB");
  });

  it("formats exact megabyte upload limits without decimals", () => {
    expect(formatUploadLimit(200 * 1024 * 1024)).toBe("200 MB");
    expect(formatUploadLimit(1024 * 1024)).toBe("1 MB");
    expect(formatUploadLimit(512 * 1024)).toBe("512.0 KB");
  });

  it("pluralizes English nouns using Intl.PluralRules", () => {
    expect(pluralize(0, "record")).toBe("records");
    expect(pluralize(1, "record")).toBe("record");
    expect(pluralize(2, "record")).toBe("records");
    expect(pluralize(21, "group")).toBe("groups");
    expect(pluralize(1, "batch", "batches")).toBe("batch");
    expect(pluralize(3, "batch", "batches")).toBe("batches");
  });

  it("formats SCREAMING_SNAKE_CASE enums to human-readable labels", () => {
    expect(formatRole("SUPER_ADMIN")).toBe("Super Admin");
    expect(formatRole("FACULTY")).toBe("Faculty");
    expect(formatLifecycleState("NOT_STARTED")).toBe("Not Started");
    expect(formatLifecycleState("LOCKED")).toBe("Locked");
    expect(formatGroupType("ACADEMIC")).toBe("Academic");
    expect(formatAccountStatus("DEACTIVATED")).toBe("Deactivated");
    expect(formatAuditOutcome("FAILURE")).toBe("Failure");
    expect(formatEnumLabel("CUSTOM_STATE_VALUE")).toBe("Custom State Value");
  });
});
