package cfgutils

import (
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fujitsu/docker-machine-driver-fsas/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
	"gopkg.in/yaml.v3"
)

// assertCloudConfigEqual decodes differing gzip+b64 contents before comparing the
// full configs. Identical contents are left untouched to preserve existing fixtures.
func assertCloudConfigEqual(t *testing.T, expected, observed map[string][]any) {
	t.Helper()
	for i, expectedItem := range expected["write_files"] {
		if i >= len(observed["write_files"]) {
			break
		}
		expectedFile, expectedOK := expectedItem.(map[string]any)
		observedFile, observedOK := observed["write_files"][i].(map[string]any)
		if !expectedOK || !observedOK || expectedFile["encoding"] != "gzip+b64" || observedFile["encoding"] != "gzip+b64" {
			continue
		}
		expectedContent, expectedOK := expectedFile["content"].(string)
		observedContent, observedOK := observedFile["content"].(string)
		if !expectedOK || !observedOK || expectedContent == observedContent {
			continue
		}
		expectedFile["content"] = decodeGzipBase64(t, expectedContent)
		observedFile["content"] = decodeGzipBase64(t, observedContent)
	}
	assert.Equal(t, expected, observed)
}

// decodeGzipBase64 lets tests compare file content instead of gzip bytes, which can vary between Go versions.
func decodeGzipBase64(t *testing.T, content string) string {
	t.Helper()
	compressed, err := base64.StdEncoding.DecodeString(content)
	require.NoError(t, err)
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	require.NoError(t, err)
	decoded, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	return string(decoded)
}

func TestIsInit_Fail(t *testing.T) {
	manager := &StandardCfgManager{}
	observed := manager.IsInit()
	assert.Equal(t, false, observed)
}

func TestIsInit_Success(t *testing.T) {
	manager := NewStandardCfgManager("[]", "")
	observed := manager.IsInit()
	assert.Equal(t, true, observed)
}

func TestPrepareMetadata(t *testing.T) {

	testCases := []struct {
		instanceId string
		hostname   string
		expected   string
	}{
		{instanceId: "12345678-1234-1234-1234-123456789012", hostname: "host1",
			expected: `dsmode: local
instance-id: 12345678-1234-1234-1234-123456789012
hostname: host1`,
		},
		{instanceId: "12345678-1234-1234-1234-123456789012", hostname: "",
			expected: `dsmode: local
instance-id: 12345678-1234-1234-1234-123456789012
hostname: `,
		},
		{instanceId: "", hostname: "host1", expected: "dsmode: local\ninstance-id: \nhostname: host1"},
		{instanceId: "", hostname: "", expected: "dsmode: local\ninstance-id: \nhostname: "},
	}

	for _, tc := range testCases {
		t.Run(tc.hostname, func(t *testing.T) {
			manager := NewStandardCfgManager("[]", "")
			observed := manager.PrepareMetadata(tc.instanceId, tc.hostname)
			assert.Equal(t, tc.expected, observed)
		})
	}
}

func Test_prepareRke2ConfigProviderId(t *testing.T) {
	testCases := []struct {
		machineUUID string
		expected    string
	}{
		{machineUUID: "cdd792f2-5591-4c18-a8bd-1c39e55dedfa",
			expected: `kubelet-arg+: "provider-id=fsas-cdi://cdd792f2-5591-4c18-a8bd-1c39e55dedfa"`},
		{machineUUID: "",
			expected: `kubelet-arg+: "provider-id=fsas-cdi://"`},
	}

	manager := NewStandardCfgManager("[]", "")

	for _, tc := range testCases {
		t.Run(tc.machineUUID, func(t *testing.T) {
			observed := manager.prepareRke2ConfigProviderId(tc.machineUUID)
			assert.Equal(t, tc.expected, observed)
		})
	}
}

func Test_prepareRke2ConfigNodeLabelsForGpu(t *testing.T) {
	testCases := []struct {
		name     string
		expected string
	}{
		{name: "no GPU resources",
			expected: ""},
	}

	manager := NewStandardCfgManager("[]", "")

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			observed := manager.prepareRke2ConfigNodeLabelsForGpu()
			assert.Equal(t, tc.expected, observed)
		})
	}
}

func Test_prepareRke2ConfigNodeLabels_Dynamic(t *testing.T) {
	devicesSpecJson := `[
		{
			"res_type": "gpu",
			"res_num": 1,
			"res_spec": {
				"condition": [
					{"column": "model", "operator": "eq", "value": "a100"}
				]
			},
			"min_resource_count": 1
		},
		{
			"res_type": "gpu",
			"res_num": 1,
			"res_spec": {
				"condition": [
					{"column": "model", "operator": "eq", "value": "L40S"}
				]
			},
			"min_resource_count": 2,
			"max_resource_count": 3
		}
	]`

	manager := NewStandardCfgManager(devicesSpecJson, "")

	labelStr := manager.prepareRke2ConfigNodeLabelsForGpu()
	expected := `kubelet-arg+: "node-labels=cohdi.io/nvidia-l40s-size-min=2,cohdi.io/nvidia-l40s-size-max=3"`
	assert.Equal(t, expected, labelStr)
}

func Test_getRke2ConfigFileContent(t *testing.T) {
	testCases := []struct {
		machineUUID string
		expected    string
	}{
		{machineUUID: "cdd792f2-5591-4c18-a8bd-1c39e55dedfa",
			expected: fmt.Sprintf(sampleRke2ConfigFileContent, "cdd792f2-5591-4c18-a8bd-1c39e55dedfa"),
		},

		{machineUUID: "1234",
			expected: fmt.Sprintf(sampleRke2ConfigFileContent, "1234"),
		},

		{machineUUID: "",
			expected: fmt.Sprintf(sampleRke2ConfigFileContent, ""),
		},
	}

	manager := NewStandardCfgManager("[]", "")

	for _, tc := range testCases {
		t.Run(tc.machineUUID, func(t *testing.T) {
			observed := manager.getRke2ConfigFileContent(tc.machineUUID)
			assert.Equal(t, tc.expected, observed)
		})
	}
}

func Test_getRke2ConfigFileContent_WithGPUResources(t *testing.T) {
	devicesSpecJson := `[
		{
			"res_type": "gpu",
			"res_num": 1,
			"res_spec": {
				"condition": [
					{"column": "model", "operator": "eq", "value": "L40S"}
				]
			},
			"min_resource_count": 1,
			"max_resource_count": 2
		}
	]`

	template := `kubelet-arg+: "provider-id=fsas-cdi://%s"
kubelet-arg+: "node-labels=cohdi.io/nvidia-l40s-size-min=1,cohdi.io/nvidia-l40s-size-max=2"`

	manager := NewStandardCfgManager(devicesSpecJson, "")
	observed := manager.getRke2ConfigFileContent("cdd792f2-5591-4c18-a8bd-1c39e55dedfa")

	expected := fmt.Sprintf(template, "cdd792f2-5591-4c18-a8bd-1c39e55dedfa")
	assert.Equal(t, expected, observed)
}

func Test_prepareRke2ConfigNodeLabels_FromExactJSON(t *testing.T) {
	devicesSpecJson := `testJson`

	var resources []models.Resource
	if err := json.Unmarshal([]byte(devicesSpecJson), &resources); err != nil {
		t.Logf("Failed to unmarshal JSON: %v", err)
	}

	manager := NewStandardCfgManager(devicesSpecJson, "")

	labels := manager.prepareRke2ConfigNodeLabelsForGpu()
	t.Logf("Generated GPU label: %s", labels)
}

func TestExtendUserdata(t *testing.T) {
	testCases := []struct {
		name              string
		readFileContent   []byte
		input             cloudInitFile
		expectedStr       string
		nrExpectedItemsWF int
		nrExpectedItemsRC int
		expectedError     error
	}{
		{name: "case 1: add 1 item to section 'runcmd'",
			readFileContent:   []byte(userdataSampleContentBothSections),
			input:             input1ItemRunCmdCast,
			expectedStr:       expectedStr2Cmd1Write,
			nrExpectedItemsRC: 2,
			nrExpectedItemsWF: 1,
			expectedError:     nil,
		},

		{name: "case 2: add 1 item to section 'runcmd' and 1 item to 'write_files'",
			readFileContent:   []byte(userdataSampleContentBothSections),
			input:             input1ItemRunCmdCast1ItemWriteFiles,
			expectedStr:       expectedStr2Cmd2Write,
			nrExpectedItemsRC: 2,
			nrExpectedItemsWF: 2,
			expectedError:     nil,
		},

		{name: "case 3: add 2 items to section 'runcmd' and 2 items to 'write_files'",
			readFileContent:   []byte(userdataSampleContentBothSections),
			input:             input2ItemsRunCmdCast2ItemsWriteFiles,
			expectedStr:       expectedStr3Cmd3Write,
			nrExpectedItemsRC: 3,
			nrExpectedItemsWF: 3,
			expectedError:     nil,
		},

		{name: "case 4: no section 'runcmd' available section 'write_files' 1 item cmd, 1 item write",
			readFileContent:   []byte(userdataSampleContentCmdNoWriteYes),
			input:             input1ItemRunCmdCast1ItemWriteFiles,
			expectedStr:       expectedStr1Cmd2Write,
			nrExpectedItemsRC: 1,
			nrExpectedItemsWF: 2,
			expectedError:     nil,
		},

		{name: "case 5: no section 'write_files' available section 'runcmd' 1 item cmd, 1 item write",
			readFileContent:   []byte(userdataSampleContentCmdYesWriteNo),
			input:             input1ItemRunCmdCast1ItemWriteFiles,
			expectedStr:       expectedStr2Cmd1WriteBis,
			nrExpectedItemsRC: 2,
			nrExpectedItemsWF: 1,
			expectedError:     nil,
		},

		{name: "case 6: no section 'write_files' neither 'runcmd' 1 item cmd, 1 item write",
			readFileContent:   []byte(userdataSampleContentNoSections),
			input:             input1ItemRunCmdCast1ItemWriteFiles,
			expectedStr:       expectedStr1Cmd1Write,
			nrExpectedItemsRC: 1,
			nrExpectedItemsWF: 1,
			expectedError:     nil,
		},

		{name: "case 7: input as empty list",
			readFileContent:   []byte(userdataSampleContentBothSections),
			input:             cloudInitFile{},
			expectedStr:       userdataSampleContentBothSections,
			nrExpectedItemsWF: 1,
			nrExpectedItemsRC: 1,
			expectedError:     nil,
		},
	}

	for _, tc := range testCases {
		var expected, observed map[string][]any
		t.Run(tc.name, func(t *testing.T) {

			tempFile, err := os.CreateTemp(t.TempDir(), "userdata.yaml")
			require.NoError(t, err, "Failed to create temp file")
			defer func() {
				err := tempFile.Close()
				require.NoError(t, err, "Failed to close temp file")
				err = os.Remove(tempFile.Name())
				require.NoError(t, err, "Failed to delete temp file")
			}()

			if _, err := tempFile.WriteString(string(tc.readFileContent)); err != nil {
				require.NoError(t, err, "Failed to write to temp file")
			}

			err = extendUserdata(tempFile.Name(), tc.input)

			if tc.expectedError != nil {
				assert.ErrorIs(t, err, tc.expectedError,
					fmt.Sprintf("expected: %v, but got: %v", tc.expectedError, err))
			} else {

				/* convert to YAML objects;
				   Since YAML maps do not preserve ordering, comparing YAML as raw text will always fail.
				   Thus compare YAML semantically and not textually.
				*/
				if err := yaml.Unmarshal([]byte(tc.expectedStr), &expected); err != nil {
					t.Fatalf("failed to unmarshal expected: %v", err)
				}

				fileContent, err := os.ReadFile(tempFile.Name())
				require.NoError(t, err, "Failed to read from temp file")
				if err := yaml.Unmarshal(fileContent, &observed); err != nil {
					t.Fatalf("failed to unmarshal observed: %v", err)
				}

				assertCloudConfigEqual(t, expected, observed)
				assert.Equal(t, tc.nrExpectedItemsRC, len(observed["runcmd"]))
				assert.Equal(t, tc.nrExpectedItemsWF, len(observed["write_files"]))
			}

		})
	}

}

func TestExtendUserdataRunCmd(t *testing.T) {
	testCases := []struct {
		name            string
		readFileContent []byte
		input           []string
		expectedStr     string
		nrExpectedItems int
		expectedError   error
	}{
		{name: "case 1: add one item to section 'runcmd'",
			readFileContent: []byte(userdataSampleContent1rc),
			input:           inputOneItemRunCmd,
			expectedStr:     expectedStr2Cmd,
			nrExpectedItems: 2,
			expectedError:   nil,
		},

		{name: "case 2: add two items to section 'runcmd'",
			readFileContent: []byte(userdataSampleContent1rc),
			input:           inputTwoItemsRunCmd,
			expectedStr:     expectedStr3Cmd,
			nrExpectedItems: 3,
			expectedError:   nil,
		},

		{name: "case 3: section 'runcmd' does not exist",
			readFileContent: []byte(userdataSampleContentNoSections),
			input:           inputOneItemRunCmd,
			expectedStr:     expectedStr1Cmd,
			nrExpectedItems: 1,
			expectedError:   nil,
		},

		{name: "case 4: no content in userdata file",
			readFileContent: []byte{},
			input:           inputOneItemRunCmd,
			expectedStr:     expectedStr1Cmd,
			nrExpectedItems: 1,
			expectedError:   nil,
		},

		{name: "case 5: input as empty list",
			readFileContent: []byte(userdataSampleContent1rc),
			input:           nil,
			expectedStr:     userdataSampleContent1rc,
			nrExpectedItems: 1,
			expectedError:   nil,
		},
	}

	for _, tc := range testCases {
		var expected, observed map[string][]any
		t.Run(tc.name, func(t *testing.T) {
			tempFile, err := os.CreateTemp(t.TempDir(), "userdata.yaml")
			require.NoError(t, err, "Failed to create temp file")
			defer func() {
				err := tempFile.Close()
				require.NoError(t, err, "Failed to close temp file")
				err = os.Remove(tempFile.Name())
				require.NoError(t, err, "Failed to delete temp file")
			}()

			if _, err := tempFile.WriteString(string(tc.readFileContent)); err != nil {
				require.NoError(t, err, "Failed to write to temp file")
			}

			sc := NewStandardCfgManager("[]", tempFile.Name())
			err = sc.ExtendUserdataRunCmd(tc.input)

			if tc.expectedError != nil {
				assert.ErrorIs(t, err, tc.expectedError,
					fmt.Sprintf("expected: %v, but got: %v", tc.expectedError, err))
			} else {

				/* convert to YAML objects;
				   Since YAML maps do not preserve ordering, comparing YAML as raw text will always fail.
				   Thus compare YAML semantically and not textually.
				*/
				if err := yaml.Unmarshal([]byte(tc.expectedStr), &expected); err != nil {
					t.Fatalf("failed to unmarshal expected: %v", err)
				}

				fileContent, err := os.ReadFile(tempFile.Name())
				require.NoError(t, err, "Failed to read from temp file")
				if err := yaml.Unmarshal(fileContent, &observed); err != nil {
					t.Fatalf("failed to unmarshal observed: %v", err)
				}

				assert.Equal(t, expected, observed)
				assert.Equal(t, tc.nrExpectedItems, len(observed["runcmd"]))
			}

		})
	}
}

func TestExtendUserdataRunCmd_YamlUnmarshalingError(t *testing.T) {

	testCases := []struct {
		name             string
		readFileContent  []byte
		expectedErrorStr []string
	}{
		{name: "case 1: invalid yaml file - random ascii chars",
			readFileContent: []byte(userdataSampleInvalidYamlContentRandomAscii),
			expectedErrorStr: []string{
				"yaml: unmarshal errors:",
				"cannot unmarshal !!str",
			},
		},
		{name: "case 2: invalid yaml file - runcmd is not list but integer",
			readFileContent: []byte(userdataSampleInvalidYamlContentRunCmdIsInteger),
			expectedErrorStr: []string{
				"yaml: unmarshal errors",
				"cannot unmarshal !!int `123` into []string",
			},
		},
		{name: "case 3: invalid yaml file - runcmd is not list but string",
			readFileContent: []byte(userdataSampleInvalidYamlContentRunCmdIsString),
			expectedErrorStr: []string{
				"yaml: unmarshal errors",
				"cannot unmarshal !!str `foobar` into []string",
			},
		},
		{name: "case 4: invalid yaml file - runcmd is not list but bool",
			readFileContent: []byte(userdataSampleInvalidYamlContentRunCmdIsBool),
			expectedErrorStr: []string{
				"yaml: unmarshal errors",
				"cannot unmarshal !!bool `true` into []string",
			},
		},
		{name: "case 5: invalid yaml file - runcmd is not list but map",
			readFileContent: []byte(userdataSampleInvalidYamlContentRunCmdIsMap),
			expectedErrorStr: []string{
				"yaml: unmarshal errors",
				"cannot unmarshal !!map into []string",
			},
		},
	}

	for _, tc := range testCases {

		t.Run(tc.name, func(t *testing.T) {
			tempFile, err := os.CreateTemp(t.TempDir(), "userdata.yaml")
			require.NoError(t, err, "Failed to create temp file")
			defer func() {
				err := tempFile.Close()
				require.NoError(t, err, "Failed to close temp file")
				err = os.Remove(tempFile.Name())
				require.NoError(t, err, "Failed to delete temp file")
			}()

			if _, err := tempFile.WriteString(string(tc.readFileContent)); err != nil {
				require.NoError(t, err, "Failed to write to temp file")
			}

			err = extendUserdata(tempFile.Name(), input1ItemRunCmdCast1ItemWriteFiles)

			if err == nil {
				t.Fatal("expected error but got nil")
			} else {
				for _, errMsg := range tc.expectedErrorStr {
					fmt.Printf("\n===> observed error: %s <===\n ", err.Error())
					assert.Contains(t, err.Error(), errMsg)
				}
			}

		})
	}
}

func TestNewCloudInitFile(t *testing.T) {

	testCases := []struct {
		name                string
		constructorArgument cloudInitFileOption
		expectedErrorStr    string
	}{
		{name: "case 1: section 'runcmd' is empty",
			constructorArgument: WithRunCmds([]string{}),
			expectedErrorStr:    "section 'runcmd' cannot be empty",
		},
		{name: "case 2: section 'write_files' is empty",
			constructorArgument: WithWriteFiles([]CloudConfigItemWriteFiles{}),
			expectedErrorStr:    "section 'write_files' cannot be empty",
		},
		{name: "case 3: section 'users' is empty",
			constructorArgument: WithUsers([]cloudConfigItemUsers{}),
			expectedErrorStr:    "section 'users' cannot be empty",
		},
		{name: "case 4: section 'bootcmd' is empty",
			constructorArgument: WithBootCmds([]string{}),
			expectedErrorStr:    "section 'bootcmd' cannot be empty",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewCloudInitFile(tc.constructorArgument)

			if err == nil {
				t.Fatal("expected error but got nil")
			} else {
				assert.Contains(t, err.Error(), tc.expectedErrorStr)
			}
		})
	}
}

func TestExtendUserdataBootCmd(t *testing.T) {
	testCases := []struct {
		name            string
		readFileContent []byte
		input           []string
		expectedStr     string
		nrExpectedItems int
		expectedError   error
	}{
		{name: "case 1: add one item to section 'bootcmd'",
			readFileContent: []byte(userdataSampleContent1bc),
			input:           inputOneItemBootCmd,
			expectedStr:     expectedStr2BootCmd,
			nrExpectedItems: 2,
			expectedError:   nil,
		},

		{name: "case 2: add two items to section 'bootcmd'",
			readFileContent: []byte(userdataSampleContent1bc),
			input:           inputTwoItemsBootCmd,
			expectedStr:     expectedStr3BootCmd,
			nrExpectedItems: 3,
			expectedError:   nil,
		},

		{name: "case 3: section 'bootcmd' does not exist",
			readFileContent: []byte(userdataSampleContentNoSections),
			input:           inputOneItemBootCmd,
			expectedStr:     expectedStr1BootCmd,
			nrExpectedItems: 1,
			expectedError:   nil,
		},

		{name: "case 4: no content in userdata file",
			readFileContent: []byte{},
			input:           inputOneItemBootCmd,
			expectedStr:     expectedStr1BootCmd,
			nrExpectedItems: 1,
			expectedError:   nil,
		},

		{name: "case 5: input as empty list",
			readFileContent: []byte(userdataSampleContent1bc),
			input:           nil,
			expectedStr:     userdataSampleContent1bc,
			nrExpectedItems: 1,
			expectedError:   nil,
		},
	}

	for _, tc := range testCases {
		var expected, observed map[string][]any
		t.Run(tc.name, func(t *testing.T) {
			tempFile, err := os.CreateTemp(t.TempDir(), "userdata.yaml")
			require.NoError(t, err, "Failed to create temp file")
			defer func() {
				err := tempFile.Close()
				require.NoError(t, err, "Failed to close temp file")
				err = os.Remove(tempFile.Name())
				require.NoError(t, err, "Failed to delete temp file")
			}()

			if _, err := tempFile.WriteString(string(tc.readFileContent)); err != nil {
				require.NoError(t, err, "Failed to write to temp file")
			}

			sc := NewStandardCfgManager("[]", tempFile.Name())
			err = sc.ExtendUserdataBootCmd(tc.input)

			if tc.expectedError != nil {
				assert.ErrorIs(t, err, tc.expectedError,
					fmt.Sprintf("expected: %v, but got: %v", tc.expectedError, err))
			} else {

				/* convert to YAML objects;
				   Since YAML maps do not preserve ordering, comparing YAML as raw text will always fail.
				   Thus compare YAML semantically and not textually.
				*/
				if err := yaml.Unmarshal([]byte(tc.expectedStr), &expected); err != nil {
					t.Fatalf("failed to unmarshal expected: %v", err)
				}

				fileContent, err := os.ReadFile(tempFile.Name())
				require.NoError(t, err, "Failed to read from temp file")
				if err := yaml.Unmarshal(fileContent, &observed); err != nil {
					t.Fatalf("failed to unmarshal observed: %v", err)
				}

				assert.Equal(t, expected, observed)
				assert.Equal(t, tc.nrExpectedItems, len(observed["bootcmd"]))
			}

		})
	}
}

func TestExtendUserdataWriteFiles(t *testing.T) {

	inputOneItemWriteFilesExe := []CloudConfigItemWriteFiles{
		NewCloudConfigItemWriteFiles("/tmp/run.sh", "#!/bin/bash",
			SetCustomPermissions(os.FileMode(0744)))}

	inputOneItemWriteFilesSetPermissions := []CloudConfigItemWriteFiles{
		NewCloudConfigItemWriteFiles("/tmp/cdi.cert", "###begin cert",
			SetCustomPermissions(os.FileMode(0400)))}

	testCases := []struct {
		name            string
		readFileContent []byte
		input           []CloudConfigItemWriteFiles
		expectedStr     string
		nrExpectedItems int
		expectedError   error
	}{

		{name: "case 1: section 'write_files' does not exist",
			readFileContent: []byte(userdataSampleContentNoSections),
			input:           inputOneItemWriteFiles,
			expectedStr:     expectedStr1Write,
			nrExpectedItems: 1,
			expectedError:   nil,
		},

		{name: "case 2: add one item to section 'write_files'",
			readFileContent: []byte(userdataSampleContentWriteFiles),
			input:           inputOneItemWriteFiles,
			expectedStr:     expectedStr2Write,
			nrExpectedItems: 2,
			expectedError:   nil,
		},

		{name: "case 3: add two items to section 'write_files'",
			readFileContent: []byte(userdataSampleContentWriteFiles),
			input:           inputTwoItemsWriteFiles,
			expectedStr:     expectedStr3Write,
			nrExpectedItems: 3,
			expectedError:   nil,
		},

		{name: "case 4: input as empty list",
			readFileContent: []byte(userdataSampleContentWriteFiles),
			input:           []CloudConfigItemWriteFiles{},
			expectedStr:     userdataSampleContentWriteFiles,
			nrExpectedItems: 1,
			expectedError:   nil,
		},

		{name: "case 5: add one item to section 'write_files' with executable attribute ",
			readFileContent: []byte(userdataSampleContentWriteFiles),
			input:           inputOneItemWriteFilesExe,
			expectedStr:     expectedStr2WriteExe,
			nrExpectedItems: 2,
			expectedError:   nil,
		},

		{name: "case 6: add one item to section 'write_files' with custom permissions ",
			readFileContent: []byte(userdataSampleContentWriteFiles),
			input:           inputOneItemWriteFilesSetPermissions,
			expectedStr:     expectedStr2WriteSetPermissions,
			nrExpectedItems: 2,
			expectedError:   nil,
		},
	}

	for _, tc := range testCases {
		var expected, observed map[string][]any
		t.Run(tc.name, func(t *testing.T) {
			tempFile, err := os.CreateTemp(t.TempDir(), "userdata.yaml")
			require.NoError(t, err, "Failed to create temp file")
			defer func() {
				err := tempFile.Close()
				require.NoError(t, err, "Failed to close temp file")
				err = os.Remove(tempFile.Name())
				require.NoError(t, err, "Failed to delete temp file")
			}()

			if _, err := tempFile.WriteString(string(tc.readFileContent)); err != nil {
				require.NoError(t, err, "Failed to write to temp file")
			}

			sc := NewStandardCfgManager("[]", tempFile.Name())

			err = sc.ExtendUserdataWriteFiles(tc.input)

			if tc.expectedError != nil {
				assert.ErrorIs(t, err, tc.expectedError,
					fmt.Sprintf("expected: %v, but got: %v", tc.expectedError, err))
			} else {

				/* convert to YAML objects;
				   Since YAML maps do not preserve ordering, comparing YAML as raw text will always fail.
				   Thus compare YAML semantically and not textually.
				*/
				if err := yaml.Unmarshal([]byte(tc.expectedStr), &expected); err != nil {
					t.Fatalf("failed to unmarshal expected: %v", err)
				}

				fileContent, err := os.ReadFile(tempFile.Name())
				require.NoError(t, err, "Failed to read from temp file")
				if err := yaml.Unmarshal(fileContent, &observed); err != nil {
					t.Fatalf("failed to unmarshal observed: %v", err)
				}

				assertCloudConfigEqual(t, expected, observed)
				assert.Equal(t, tc.nrExpectedItems, len(observed["write_files"]))
			}

		})
	}

}

func Test_userdataFile_not_exists(t *testing.T) {

	testCases := []struct {
		name           string
		testedFunction func() error
	}{

		{name: "case 1: method 'extendUserdata'",
			testedFunction: func() error {
				err := extendUserdata("some-non-existing-file", cloudInitFile{})
				return err
			},
		},
		{name: "case 2: method 'ExtendUserdataWriteFiles'",
			testedFunction: func() error {
				sc := NewStandardCfgManager("[]", "some-non-existing-file")
				err := sc.ExtendUserdataWriteFiles([]CloudConfigItemWriteFiles{NewCloudConfigItemWriteFiles("", "")})
				return err
			},
		},
		{name: "case 3: method 'ExtendUserdataRunCmd'",
			testedFunction: func() error {
				sc := NewStandardCfgManager("[]", "some-non-existing-file")
				err := sc.ExtendUserdataRunCmd([]string{""})
				return err
			},
		},
		{name: "case 4: method 'ExtendUserdataBootCmd'",
			testedFunction: func() error {
				sc := NewStandardCfgManager("[]", "some-non-existing-file")
				err := sc.ExtendUserdataBootCmd([]string{""})
				return err
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.testedFunction()
			if err == nil {
				t.Fatal("expected error bot got nil")
			} else {
				assert.ErrorIs(t, err, fs.ErrNotExist,
					fmt.Sprintf("expected: %v, but got: %v", fs.ErrNotExist, err))
			}
		})
	}

}

func TestImplantRKE2Config(t *testing.T) {
	testCases := []struct {
		name            string
		readFileContent []byte
		expectedStr     string
		expectedError   error
	}{
		{name: "case 1: cloud-init does not contain any sections",
			readFileContent: []byte(userdataSampleContentNoSections),
			expectedStr:     expectedImplantRke2Config2wf,
			expectedError:   nil,
		},

		{name: "case 2: cloud-init contains section 'run_cmd'",
			readFileContent: []byte(userdataSampleContent1rc),
			expectedStr:     expectedImplantRke2Config1rc2wf,
			expectedError:   nil,
		},

		{name: "case 3: cloud-init contains section 'write_files'",
			readFileContent: []byte(userdataSampleContent1wf),
			expectedStr:     expectedImplantRke2Config3wf,
			expectedError:   nil,
		},
	}

	var expected, observed map[string][]any

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tempFile, err := os.CreateTemp(t.TempDir(), "userdata.yaml")
			require.NoError(t, err, "Failed to create temp file")
			defer func() {
				err := tempFile.Close()
				require.NoError(t, err, "Failed to close temp file")
				err = os.Remove(tempFile.Name())
				require.NoError(t, err, "Failed to delete temp file")
			}()

			if _, err := tempFile.WriteString(string(tc.readFileContent)); err != nil {
				require.NoError(t, err, "Failed to write to temp file")
			}

			sc := NewStandardCfgManager("[]", tempFile.Name())
			err = sc.ImplantRKE2Config(sampleRke2ConfigName, "1892dc56-3bae-4e5a-9af0-2fcadaf24128")

			if tc.expectedError != nil {
				assert.ErrorIs(t, err, tc.expectedError,
					fmt.Sprintf("expected: %v, but got: %v", tc.expectedError, err))
			} else {

				/* convert to YAML objects;
				   Since YAML maps do not preserve ordering, comparing YAML as raw text will always fail.
				   Thus compare YAML semantically and not textually.
				*/
				if err := yaml.Unmarshal([]byte(tc.expectedStr), &expected); err != nil {
					t.Fatalf("failed to unmarshal expected: %v", err)
				}

				fileContent, err := os.ReadFile(tempFile.Name())
				require.NoError(t, err, "Failed to read from temp file")
				if err := yaml.Unmarshal(fileContent, &observed); err != nil {
					t.Fatalf("failed to unmarshal observed: %v", err)
				}

				assertCloudConfigEqual(t, expected, observed)
			}

		})
	}
}

func TestImplantSSHKey(t *testing.T) {
	testCases := []struct {
		name              string
		readFileContent   []byte
		nrItemsRunCmd     int
		nrItemsWriteFiles int
		expectedError     error
	}{
		{name: "case 1: empty cloud-init file",
			readFileContent:   []byte(userdataSampleContentNoSections),
			nrItemsRunCmd:     0,
			nrItemsWriteFiles: 0,
			expectedError:     nil,
		},

		{name: "case 2: cloud-init file with single section 'runcmd'",
			readFileContent:   []byte(userdataSampleContent),
			nrItemsRunCmd:     1,
			nrItemsWriteFiles: 0,
			expectedError:     nil,
		},

		{name: "case 3: cloud-init file with single section 'write_files'",
			readFileContent:   []byte(userdataSampleContentWriteFiles),
			nrItemsRunCmd:     0,
			nrItemsWriteFiles: 1,
			expectedError:     nil,
		},

		{name: "case 4: cloud-init file with both sections 'runcmd' and 'write_files'",
			readFileContent:   []byte(userdataSampleContentBothSections),
			nrItemsRunCmd:     1,
			nrItemsWriteFiles: 1,
			expectedError:     nil,
		},
	}

	sshUser := "rancher"

	for _, tc := range testCases {
		var observed map[string][]any
		t.Run(tc.name, func(t *testing.T) {
			userdataFile, err := os.CreateTemp(t.TempDir(), "userdata.yaml")
			require.NoError(t, err, "Failed to create temp file")
			defer func() {
				err := userdataFile.Close()
				require.NoError(t, err, "Failed to close temp file")
				err = os.Remove(userdataFile.Name())
				require.NoError(t, err, "Failed to delete temp file")
			}()

			if _, err := userdataFile.WriteString(string(tc.readFileContent)); err != nil {
				require.NoError(t, err, "Failed to write to temp file")
			}

			tempDir := t.TempDir()
			sshPrivKeyPath := filepath.Join(tempDir, "id_rsa")
			require.NoError(t, os.WriteFile(sshPrivKeyPath+".pub", []byte("ssh-rsa AAAAB3NzaC1yc"), 0600))

			sc := NewStandardCfgManager("[]", userdataFile.Name())
			err = sc.ImplantSSHKey(sshPrivKeyPath, sshUser)

			if tc.expectedError != nil {
				assert.ErrorIs(t, err, tc.expectedError,
					fmt.Sprintf("expected: %v, but got: %v", tc.expectedError, err))
			} else {

				/* convert to YAML objects;
				   Since YAML maps do not preserve ordering, comparing YAML as raw text will always fail.
				   Thus compare YAML semantically and not textually.
				*/
				fileContent, err := os.ReadFile(userdataFile.Name())
				require.NoError(t, err, "Failed to read from temp file")
				if err := yaml.Unmarshal(fileContent, &observed); err != nil {
					t.Fatalf("failed to unmarshal observed: %v", err)
				}

				username := observed["users"][0].(map[string]any)["name"].(string)
				assert.Equal(t, sshUser, username)

				assert.NotNil(t, observed["users"])
				assert.Equal(t, len(observed["users"]), 1, "Expected exactly one user in the cloud-init config")
				userMap := observed["users"][0].(map[string]any)

				assert.NotNil(t, userMap["ssh_authorized_keys"])
				sshKeys := userMap["ssh_authorized_keys"].([]any)
				assert.Equal(t, len(sshKeys), 1)

				if _, ok := observed["runcmd"]; ok {
					assert.Equal(t, len(observed["runcmd"]), tc.nrItemsRunCmd, "Number of items differ for 'runcmd'")
				}

				if _, ok := observed["write_files"]; ok {
					assert.Equal(t, len(observed["write_files"]), tc.nrItemsWriteFiles, "Number of items differ for 'write_files'")
				}
			}

		})
	}
}

func TestInjectOSRegistration(t *testing.T) {
	testCases := []struct {
		name            string
		readFileContent []byte
		expectedStr     string
		expectedError   error
	}{
		{name: "case 1: cloud-init does not contain any sections",
			readFileContent: []byte(userdataSampleContentNoSections),
			expectedStr:     expectedSuseProducts1rc1wf,
			expectedError:   nil,
		},

		{name: "case 2: cloud-init contains section 'run_cmd'",
			readFileContent: []byte(userdataSampleContent1rc),
			expectedStr:     expectedSuseProduct2rc1wf,
			expectedError:   nil,
		},

		{name: "case 3: cloud-init contains section 'write_files'",
			readFileContent: []byte(userdataSampleContent1wf),
			expectedStr:     expectedSuseProduct1rc2wf,
			expectedError:   nil,
		},
	}

	for _, tc := range testCases {
		var expected, observed map[string][]any

		t.Run(tc.name, func(t *testing.T) {
			tempFile, err := os.CreateTemp(t.TempDir(), "userdata.yaml")
			require.NoError(t, err, "Failed to create temp file")
			defer func() {
				err := tempFile.Close()
				require.NoError(t, err, "Failed to close temp file")
				err = os.Remove(tempFile.Name())
				require.NoError(t, err, "Failed to delete temp file")
			}()

			if _, err := tempFile.WriteString(string(tc.readFileContent)); err != nil {
				require.NoError(t, err, "Failed to write to temp file")
			}

			sc := NewStandardCfgManager("[]", tempFile.Name())

			err = sc.InjectOSRegistration("111-222-333", "john@doe")

			if tc.expectedError != nil {
				assert.ErrorIs(t, err, tc.expectedError,
					fmt.Sprintf("expected: %v, but got: %v", tc.expectedError, err))
			} else {

				/* convert to YAML objects;
				   Since YAML maps do not preserve ordering, comparing YAML as raw text will always fail.
				   Thus compare YAML semantically and not textually.
				*/
				if err := yaml.Unmarshal([]byte(tc.expectedStr), &expected); err != nil {
					t.Fatalf("failed to unmarshal expected: %v", err)
				}

				fileContent, err := os.ReadFile(tempFile.Name())
				require.NoError(t, err, "Failed to read from temp file")
				if err := yaml.Unmarshal(fileContent, &observed); err != nil {
					t.Fatalf("failed to unmarshal observed: %v", err)
				}

				assertCloudConfigEqual(t, expected, observed)
			}

		})
	}
}

func TestPrepareNetworkConfigSuccess(t *testing.T) {
	manager := NewStandardCfgManager("[]", "")

	networkConfigString, err := manager.PrepareNetworkConfig(models.ExpectedLanportsWithType, models.ExpectedSubnets)
	assert.NoError(t, err)
	assert.NotEmpty(t, networkConfigString)

	var config models.NetworkSpec
	err = yaml.Unmarshal([]byte(networkConfigString), &config)
	assert.NoError(t, err)

	assert.Contains(t, networkConfigString, "version:")
	assert.NotContains(t, networkConfigString, "network:")

	// Verify ethernets: 2 baremetal, 2 provisioning, 1 custom
	assert.Len(t, config.Ethernets, 5)
	assert.Contains(t, config.Ethernets, "bare0")
	assert.Contains(t, config.Ethernets, "bare1")
	assert.Contains(t, config.Ethernets, "prov2")
	assert.Contains(t, config.Ethernets, "prov3")
	assert.Contains(t, config.Ethernets, "custom4")

	// Verify bond created from onboard interfaces (idx 1 and 2)
	assert.Len(t, config.Bonds, 1)
	bond := config.Bonds["bond0"]
	assert.ElementsMatch(t, []string{"bare0", "bare1"}, bond.Interfaces)
	assert.True(t, bond.DHCP4)
	assert.Equal(t, models.BondModeActiveBackup, bond.Parameters.Mode)
	assert.Equal(t, models.FailoverMacPolicyActive, bond.Parameters.FailoverMacPolicy)
}

func TestPrepareNetworkConfigNoRenderer(t *testing.T) {
	manager := NewStandardCfgManager("[]", "")
	lanports := []models.Lanport{
		{SubnetUUID: "baremetal", MACAddress: "30:e2:71:00:01:43", LanportIdx: 1, NicType: models.NicTypeOnboard},
		{SubnetUUID: "provisioning", MACAddress: "6c:92:cf:4f:59:a1", LanportIdx: 3, NicType: models.NicTypeOnboard},
		{SubnetUUID: "baremetal", MACAddress: "6c:92:cf:4f:59:a0", LanportIdx: 2, NicType: models.NicTypeOnboard},
	}

	got, err := manager.PrepareNetworkConfig(lanports, map[string]string{
		"baremetal": "baremetal", "provisioning": "provisioning",
	})
	require.NoError(t, err)

	expected := `version: 2
ethernets:
  bare0:
    match:
      macaddress: 30:e2:71:00:01:43
    dhcp4: true
  bare2:
    match:
      macaddress: 6c:92:cf:4f:59:a0
    dhcp4: true
  prov1:
    match:
      macaddress: 6c:92:cf:4f:59:a1
    dhcp4: true
bonds:
  bond0:
    interfaces: [bare0, bare2]
    dhcp4: true
    parameters:
      mode: active-backup
      fail-over-mac-policy: active
`
	var expectedConfig, actualConfig map[string]interface{}
	require.NoError(t, yaml.Unmarshal([]byte(expected), &expectedConfig))
	require.NoError(t, yaml.Unmarshal([]byte(got), &actualConfig))
	assert.Equal(t, expectedConfig, actualConfig)
}

func TestPrepareNetworkConfigEmptyLanports(t *testing.T) {
	manager := NewStandardCfgManager("[]", "")

	networkConfigString, err := manager.PrepareNetworkConfig([]models.Lanport{}, models.ExpectedSubnets)
	assert.Error(t, err)
	assert.Empty(t, networkConfigString)
	assert.Contains(t, err.Error(), "no lanports available")
}

func TestPrepareNetworkConfigAllComposableNoBond(t *testing.T) {
	manager := NewStandardCfgManager("[]", "")

	lanports := []models.Lanport{
		{
			LanportUUID: "aaa",
			SubnetUUID:  "123e4567-e89b-12d3-a456-426614174000",
			MACAddress:  "AA:BB:CC:DD:EE:01",
			LanportIdx:  1,
			NicType:     models.NicTypeComposable,
		},
		{
			LanportUUID: "bbb",
			SubnetUUID:  "123e4567-e89b-12d3-a456-426614174000",
			MACAddress:  "AA:BB:CC:DD:EE:02",
			LanportIdx:  2,
			NicType:     models.NicTypeComposable,
		},
	}

	networkConfigString, err := manager.PrepareNetworkConfig(lanports, models.ExpectedSubnets)
	assert.NoError(t, err)
	assert.NotEmpty(t, networkConfigString)

	var config models.NetworkSpec
	err = yaml.Unmarshal([]byte(networkConfigString), &config)
	assert.NoError(t, err)
	assert.Empty(t, config.Bonds, "No bond should be created for composable-only lanports")
	assert.Len(t, config.Ethernets, 2)
}

func TestPrepareNetworkConfigSingleOnboardNoBond(t *testing.T) {
	manager := NewStandardCfgManager("[]", "")

	lanports := []models.Lanport{
		{
			LanportUUID: "aaa",
			SubnetUUID:  "123e4567-e89b-12d3-a456-426614174000",
			MACAddress:  "AA:BB:CC:DD:EE:01",
			LanportIdx:  1,
			NicType:     models.NicTypeOnboard,
		},
		{
			LanportUUID: "bbb",
			SubnetUUID:  "78901234-5678-9abc-def0-1234567890ab",
			MACAddress:  "AA:BB:CC:DD:EE:02",
			LanportIdx:  3,
			NicType:     models.NicTypeComposable,
		},
	}

	networkConfigString, err := manager.PrepareNetworkConfig(lanports, models.ExpectedSubnets)
	assert.NoError(t, err)

	var config models.NetworkSpec
	err = yaml.Unmarshal([]byte(networkConfigString), &config)
	assert.NoError(t, err)
	assert.Empty(t, config.Bonds, "Bond requires at least 2 onboard interfaces")
	assert.Len(t, config.Ethernets, 2)
}

func TestPrepareNetworkConfigCustomSubnetNaming(t *testing.T) {
	manager := NewStandardCfgManager("[]", "")

	unknownSubnetUUID := "ffffffff-ffff-ffff-ffff-ffffffffffff"
	lanports := []models.Lanport{
		{
			LanportUUID: "aaa",
			SubnetUUID:  unknownSubnetUUID,
			MACAddress:  "AA:BB:CC:DD:EE:01",
			LanportIdx:  5,
			NicType:     models.NicTypeUndetermined,
		},
	}

	networkConfigString, err := manager.PrepareNetworkConfig(lanports, models.ExpectedSubnets)
	assert.NoError(t, err)

	var config models.NetworkSpec
	err = yaml.Unmarshal([]byte(networkConfigString), &config)
	assert.NoError(t, err)
	_, hasCustom := config.Ethernets["custom0"]
	assert.True(t, hasCustom, "Unknown subnet should produce 'custom' prefix")
}

func TestPrepareNetworkConfigMissingSubnetKeys(t *testing.T) {
	testCases := []struct {
		name             string
		subnets          map[string]string
		expectedErrorStr string
	}{
		{name: "missing baremetal key",
			subnets:          map[string]string{"provisioning": "uuid1"},
			expectedErrorStr: "baremetal",
		},
		{name: "missing provisioning key",
			subnets:          map[string]string{"baremetal": "uuid1"},
			expectedErrorStr: "provisioning",
		},
		{name: "empty subnets map",
			subnets:          map[string]string{},
			expectedErrorStr: "provisioning",
		},
	}

	manager := NewStandardCfgManager("[]", "")
	lanports := []models.Lanport{
		{LanportUUID: "aaa", SubnetUUID: "some-uuid", MACAddress: "AA:BB:CC:DD:EE:01", LanportIdx: 1},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := manager.PrepareNetworkConfig(lanports, tc.subnets)
			assert.Error(t, err)
			assert.Contains(t, err.Error(), tc.expectedErrorStr)
		})
	}
}

func TestRemoveFirstSSHLogin(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	privateKeyBytes, err := x509.MarshalPKCS8PrivateKey(privateKey)
	require.NoError(t, err)

	privateKeyPath := filepath.Join(t.TempDir(), "id_ed25519")
	require.NoError(t, os.WriteFile(privateKeyPath, pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: privateKeyBytes,
	}), 0600))

	userDataPath := filepath.Join(t.TempDir(), "user-data")
	require.NoError(t, os.WriteFile(userDataPath, nil, 0600))

	manager := NewStandardCfgManager("[]", userDataPath)
	require.NoError(t, manager.RemoveFirstSSHLogin(privateKeyPath))

	sshPublicKey, err := ssh.NewPublicKey(publicKey)
	require.NoError(t, err)
	expectedPublicKey := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPublicKey)))
	expectedCommand := fmt.Sprintf(
		`sed -i "\|^%s.*|d" /home/rancher/.ssh/authorized_keys`,
		expectedPublicKey,
	)

	userData, err := os.ReadFile(userDataPath)
	require.NoError(t, err)
	var observed map[string][]string
	require.NoError(t, yaml.Unmarshal(userData, &observed))
	assert.Equal(t, []string{expectedCommand}, observed["runcmd"])
}

func TestRemoveFirstSSHLogin_PrivateKeyError(t *testing.T) {
	testCases := []struct {
		name        string
		keyContents []byte
		keyExists   bool
		errorText   string
	}{
		{
			name:      "private key does not exist",
			keyExists: false,
			errorText: "read private key:",
		},
		{
			name:        "private key is invalid",
			keyContents: []byte("not a private key"),
			keyExists:   true,
			errorText:   "parse private key:",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			privateKeyPath := filepath.Join(t.TempDir(), "id_ed25519")
			if tc.keyExists {
				require.NoError(t, os.WriteFile(privateKeyPath, tc.keyContents, 0600))
			}

			manager := NewStandardCfgManager("[]", filepath.Join(t.TempDir(), "user-data"))
			err := manager.RemoveFirstSSHLogin(privateKeyPath)
			require.Error(t, err)
			assert.ErrorContains(t, err, tc.errorText)
		})
	}
}

func TestRemoveFirstSSHLogin_ExtendUserdataError(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	privateKeyBytes, err := x509.MarshalPKCS8PrivateKey(privateKey)
	require.NoError(t, err)

	privateKeyPath := filepath.Join(t.TempDir(), "id_ed25519")
	require.NoError(t, os.WriteFile(privateKeyPath, pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: privateKeyBytes,
	}), 0600))

	manager := NewStandardCfgManager("[]", filepath.Join(t.TempDir(), "missing", "user-data"))
	err = manager.RemoveFirstSSHLogin(privateKeyPath)
	require.Error(t, err)
	assert.ErrorIs(t, err, fs.ErrNotExist)
}
