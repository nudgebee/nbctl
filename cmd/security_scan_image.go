package cmd

import (
	"fmt"

	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/spf13/cobra"
)

var securityScanImageCmd = &cobra.Command{
	Use:   "scan-image <workload>",
	Short: "Scan the container images a workload is running",
	Long: `Start a security scan of the container images a workload is running. The scan runs
in the cluster and takes a few minutes; read the result with
"nbctl security list-image-cves".`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		namespace, _ := cmd.Flags().GetString("namespace")
		accountID, err := resolveAccountID(cmd)
		if err != nil {
			return err
		}

		req := client.NewRequest(`
			mutation SecurityScanImage($object: security_scan_image_input!) {
				security_scan_image(object: $object) {
					data
				}
			}
		`)
		req.Var("object", map[string]any{
			"account_id": accountID,
			"namespace":  namespace,
			"workload":   args[0],
		})

		var respData struct {
			SecurityScanImage struct {
				Data []any `json:"data"`
			} `json:"security_scan_image"`
		}
		if err := client.NewClient().Run(cmd.Context(), req, &respData); err != nil {
			return err
		}

		if format.GetFormat().Get() == "json" {
			format.GetFormat().Print(respData.SecurityScanImage)
			return nil
		}
		out := format.GetFormat().GetOutput()
		_, _ = fmt.Fprintf(out, "Started scanning %d image(s) of %s/%s:\n", len(respData.SecurityScanImage.Data), namespace, args[0])
		for _, image := range respData.SecurityScanImage.Data {
			_, _ = fmt.Fprintf(out, "  %v\n", image)
		}
		return nil
	},
}

func init() {
	securityCmd.AddCommand(securityScanImageCmd)
	securityScanImageCmd.Flags().String("namespace", "", "Workload namespace (required)")
	securityScanImageCmd.Flags().String("account-id", "", "Account ID (overrides profile)")
	_ = securityScanImageCmd.MarkFlagRequired("namespace")
}
