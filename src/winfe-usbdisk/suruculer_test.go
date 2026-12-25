package main

import "testing"

const ornekPnputil = `Microsoft PnP Utility

Instance ID:                PCI\VEN_8086&DEV_51F0&SUBSYS_00748086&REV_01\3&11583659&0&A3
Device Description:         Network Controller
Class Name:                 Unknown
Status:                     Problem
Problem Code:               28 (0x1C) [CM_PROB_FAILED_INSTALL]
Hardware IDs:               PCI\VEN_8086&DEV_51F0&SUBSYS_00748086&REV_01
                            PCI\VEN_8086&DEV_51F0&SUBSYS_00748086
                            PCI\VEN_8086&DEV_51F0&CC_028000
                            PCI\VEN_8086&DEV_51F0&CC_0280
Compatible IDs:             PCI\VEN_8086&DEV_51F0&REV_01
                            PCI\VEN_8086&DEV_51F0
                            PCI\CC_028000

Instance ID:                ACPI\INTC1055\2&daba3ff&0
Device Description:         Unknown
Status:                     Problem
Hardware IDs:               ACPI\VEN_INTC&DEV_1055
                            ACPI\INTC1055
                            *INTC1055
`

func TestParseEksikAygitlar(t *testing.T) {
	a := parseEksikAygitlar(ornekPnputil)
	if len(a) != 2 {
		t.Fatalf("2 aygit beklenir, %d: %+v", len(a), a)
	}
	if a[0].Ad != "Network Controller" || len(a[0].Kimlik) != 7 || a[0].Kimlik[5] != `PCI\VEN_8086&DEV_51F0` {
		t.Fatalf("ilk aygit yanlis: %+v", a[0])
	}
	if len(a[1].Kimlik) != 2 || a[1].Kimlik[1] != `ACPI\INTC1055` {
		t.Fatalf("ikinci aygit yanlis (yildizli kimlik haric 2 beklenir): %+v", a[1])
	}
}
