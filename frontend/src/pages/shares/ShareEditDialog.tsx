import {
  Alert,
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogContentText,
  DialogTitle,
} from "@mui/material";
import { useEffect, useState } from "react";

import type { SharedResource } from "../../store/sratApi";
import { Usage } from "../../store/sratApi";
import { ShareEditForm } from "./components/ShareEditForm";
import type { ShareEditProps } from "./types";

interface ShareEditDialogProps {
  open: boolean;
  onClose: (data?: ShareEditProps) => void;
  onSave?: (data: ShareEditProps) => void | Promise<void>;
  objectToEdit?: ShareEditProps;
  shares?: SharedResource[]; // Added to receive shares data
  onDeleteSubmit?: (shareName: string, shareData: SharedResource) => void; // Added for delete action
  onToggleEnabled?: (enabled: boolean) => void; // Added for enable/disable toggle
}

export function ShareEditDialog(props: ShareEditDialogProps) {
  const [submitError, setSubmitError] = useState<string | null>(null);

  useEffect(() => {
    if (props.open) {
      setSubmitError(null);
    }
  }, [props.open]);

  async function handleSaveSubmit(data?: ShareEditProps) {
    if (!data) {
      props.onClose();
      return;
    }
    setSubmitError(null);
    try {
      if (props.onSave) {
        await props.onSave(data);
      } else {
        props.onClose(data);
        return;
      }
      props.onClose(data);
    } catch (err: any) {
      const message =
        err?.data?.detail ||
        err?.data?.title ||
        err?.message ||
        "Failed to save share.";
      setSubmitError(message);
    }
  }

  function handleCloseSubmit(data?: ShareEditProps) {
    if (!data) {
      props.onClose();
      return;
    }
    void handleSaveSubmit(data);
  }

  const handleDelete = (shareName: string, shareData: SharedResource) => {
    if (props.onDeleteSubmit) {
      props.onDeleteSubmit(shareName, shareData);
    }
    props.onClose(); // Close the dialog after delete
  };

  return (
    <Dialog
      open={props.open}
      onClose={(_event, reason) => {
        if (reason && reason === "backdropClick") {
          return; // Prevent dialog from closing on backdrop click
        }
        handleCloseSubmit(); // Proceed with closing for other reasons (e.g., explicit button calls)
      }}
      maxWidth="md"
      fullWidth
    >
      <DialogTitle>
        {props.objectToEdit?.org_name === undefined
          ? "Create New Share"
          : "Edit Share"}
      </DialogTitle>
      <DialogContent>
        <DialogContentText sx={{ mb: 2 }}>
          Please enter share properties.
        </DialogContentText>
        {submitError && (
          <Alert severity="error" sx={{ mb: 2 }}>
            {submitError}
          </Alert>
        )}
        <ShareEditForm
          shareData={props.objectToEdit}
          shares={props.shares}
          onSubmit={handleCloseSubmit}
          onDelete={handleDelete}
          showActions={false}
          variant="plain"
        />
      </DialogContent>
      <DialogActions>
        {props.objectToEdit?.org_name &&
          props.objectToEdit?.usage !== Usage.Internal &&
          props.onDeleteSubmit && (
            <Button
              onClick={() => {
                // Ensure objectToEdit and org_name are valid before calling onDeleteSubmit
                if (props.objectToEdit?.org_name && props.onDeleteSubmit) {
                  props.onDeleteSubmit(
                    props.objectToEdit.org_name,
                    props.objectToEdit,
                  );
                }
                handleCloseSubmit(); // Close the dialog
              }}
              color="error"
              variant="outlined"
            >
              Delete
            </Button>
          )}
        <Button
          onClick={() => handleCloseSubmit()}
          variant="outlined"
          color="secondary"
        >
          Cancel
        </Button>
        <Button
          type="submit"
          form="editshareform"
          variant="outlined"
          color="success"
        >
          {props.objectToEdit?.org_name === undefined ? "Create" : "Apply"}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
