import { render, screen } from "@testing-library/react";
import { useForm } from "react-hook-form";
import { FormContainer } from "react-hook-form-mui";
import { describe, expect, it } from "vitest";

import { type Partition, Usage } from "../../../../store/sratApi";
import type { FirstShareFormData } from "../../types";
import type { WizardPartitionOption } from "../../utils";
import { FirstShareStepContent } from "../FirstShareStepContent";

const availablePartitions: WizardPartitionOption[] = [
  {
    partitionId: "p1",
    displayName: "Data (TestDisk)",
    suggestedShareName: "Data",
    partition: { id: "p1", name: "Data" } as Partition,
  },
];

function RenderStep({
  protectedMode,
  selectedPartitionId = "p1",
}: {
  protectedMode: boolean;
  selectedPartitionId?: string;
}) {
  const formContext = useForm<FirstShareFormData>({
    defaultValues: {
      partitionId: "",
      shareName: "",
      usage: Usage.None,
    },
  });

  return (
    <FormContainer formContext={formContext} onSuccess={() => {}}>
      <FirstShareStepContent
        availablePartitions={availablePartitions}
        hasAvailablePartitions
        isVolumesLoading={false}
        selectedPartitionId={selectedPartitionId}
        protectedMode={protectedMode}
      />
    </FormContainer>
  );
}

describe("FirstShareStepContent", () => {
  it("explains protected mode and disables mount and share inputs", () => {
    render(<RenderStep protectedMode />);

    expect(
      screen.getByText(/mounting partitions and creating shares is disabled/i),
    ).toBeTruthy();
    expect(
      screen.getByText(/configure shares later in settings/i),
    ).toBeTruthy();
    expect(
      screen.getByRole("combobox", { name: /partition to mount/i }),
    ).toBeDisabled();
    expect(screen.getByLabelText("Share Name")).toBeDisabled();
    expect(
      screen.getByRole("combobox", { name: /home assistant usage/i }),
    ).toHaveAttribute("aria-disabled", "true");
  });

  it("keeps mount and share inputs enabled outside protected mode", () => {
    render(<RenderStep protectedMode={false} />);

    expect(
      screen.queryByText(
        /mounting partitions and creating shares is disabled/i,
      ),
    ).toBeNull();
    expect(
      screen.getByRole("combobox", { name: /partition to mount/i }),
    ).toBeEnabled();
    expect(screen.getByLabelText("Share Name")).toBeEnabled();
    expect(
      screen.getByRole("combobox", { name: /home assistant usage/i }),
    ).not.toHaveAttribute("aria-disabled");
  });
});
