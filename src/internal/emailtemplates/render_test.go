package emailtemplates

import (
	"strings"
	"testing"
)

func sampleData() ClientCreatedData {
	return ClientCreatedData{
		ClientName:          "Acme Industries",
		Username:            "9036302806",
		GeneratePasswordURL: "https://client.urmediconnect.com/login",
		PortalURL:           "https://client.urmediconnect.com/",
		LogoURL:             "https://urmediconnect.com/img/logo.jpeg",
		SupportPhone:        "+91 9036302806",
		SupportEmail:        "support@urmediconnect.com",
		Year:                2026,
	}
}

func TestRenderClientCreated_MediAdmin(t *testing.T) {
	html, err := RenderClientCreated("MediAdmin", sampleData())
	if err != nil {
		t.Fatalf("RenderClientCreated MediAdmin: %v", err)
	}
	for _, want := range []string{
		"UrMediconnect",
		"Acme Industries",
		"9036302806",
		"https://client.urmediconnect.com/",
		"https://urmediconnect.com/img/logo.jpeg",
		"7411558079",
		"support@urmediconnect.com",
		"&copy; 2026",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("MediAdmin HTML missing %q", want)
		}
	}
	if strings.Contains(html, "Team MedLyfe") {
		t.Error("MediAdmin template should not use MedLyfe branding")
	}
}

func TestRenderClientCreated_MediAdmin_resetPasswordHref(t *testing.T) {
	data := sampleData()
	data.GeneratePasswordURL = "https://client.urmediconnect.com/reset-password?token=abc%2Fdef%2Bghi%3D"
	html, err := RenderClientCreated("MediAdmin", data)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "%252F") || strings.Contains(html, "%252B") {
		t.Fatal("href double-encoded the reset token")
	}
	if !strings.Contains(html, "reset-password?token=abc%2Fdef%2Bghi%3D") {
		t.Fatalf("href missing encoded token URL")
	}
}

func TestRenderClientCreated_MedLyfe(t *testing.T) {
	html, err := RenderClientCreated("MedLyfe", sampleData())
	if err != nil {
		t.Fatalf("RenderClientCreated MedLyfe: %v", err)
	}
	for _, want := range []string{
		"MedLyfe Health",
		"Dear <strong>Acme Industries</strong>",
		"9036302806",
		"https://client.urmediconnect.com/login",
		"https://client.urmediconnect.com/",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("MedLyfe HTML missing %q", want)
		}
	}
	if strings.Contains(html, "[Client Name]") || strings.Contains(html, "[USER_ID]") || strings.Contains(html, "[SET_PASSWORD_LINK]") {
		t.Error("MedLyfe HTML still has unresolved placeholders")
	}
	if strings.Contains(html, "UrMediconnect") {
		t.Error("MedLyfe template should not use UrMediconnect branding")
	}
}

func TestRenderLabCreated_MedLyfe(t *testing.T) {
	html, err := RenderLabCreated("MedLyfe", LabCreatedData{
		LabName:             "City Diagnostics",
		Username:            "9876543210",
		GeneratePasswordURL: "https://lab.medlyfehealth.com/reset-password?token=abc%2B",
		PortalURL:           "https://lab.medlyfehealth.com/",
		Year:                2026,
	})
	if err != nil {
		t.Fatalf("RenderLabCreated MedLyfe: %v", err)
	}
	for _, want := range []string{
		"Dear <strong>City Diagnostics</strong>",
		"9876543210",
		"reset-password?token=abc%2B",
		"Laboratory",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("MedLyfe lab HTML missing %q", want)
		}
	}
}

func TestRenderEmployeeCreated_MedLyfe(t *testing.T) {
	html, err := RenderEmployeeCreated("MedLyfe", EmployeeCreatedData{
		FullName:            "Priya Sharma",
		Username:            "9876543210",
		GeneratePasswordURL: "https://ops.medlyfehealth.com/reset-password?token=abc%2B",
		PortalURL:           "https://ops.medlyfehealth.com/",
		Year:                2026,
	})
	if err != nil {
		t.Fatalf("RenderEmployeeCreated MedLyfe: %v", err)
	}
	for _, want := range []string{
		"Dear <strong>Priya Sharma</strong>",
		"9876543210",
		"reset-password?token=abc%2B",
		"Employee",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("MedLyfe employee HTML missing %q", want)
		}
	}
}

func TestRenderStoreCreated_MedLyfe(t *testing.T) {
	html, err := RenderStoreCreated("MedLyfe", StoreCreatedData{
		StoreName:           "Koramangala Store",
		Username:            "9000000001",
		GeneratePasswordURL: "https://client.medlyfehealth.com/reset-password?token=abc%2B",
		PortalURL:           "https://client.medlyfehealth.com/",
		Year:                2026,
	})
	if err != nil {
		t.Fatalf("RenderStoreCreated MedLyfe: %v", err)
	}
	for _, want := range []string{
		"Dear <strong>Koramangala Store</strong>",
		"9000000001",
		"reset-password?token=abc%2B",
		"Store",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("MedLyfe store HTML missing %q", want)
		}
	}
	if strings.Contains(html, "[Store Name]") {
		t.Error("store template still has unresolved placeholders")
	}
}

func TestResolveTemplatePath_MedLyfeStore(t *testing.T) {
	path, err := ResolveTemplatePath("MedLyfe", EventStoreCreated)
	if err != nil {
		t.Fatalf("store MedLyfe: %v", err)
	}
	if path != "templates/MedLyfe/store_created.html" {
		t.Errorf("store path got %q", path)
	}
}

func TestResolveTemplatePath_schemaFolderAndFallback(t *testing.T) {
	path, err := ResolveTemplatePath("mediadmin", EventClientCreated)
	if err != nil {
		t.Fatalf("case-insensitive MediAdmin: %v", err)
	}
	if path != "templates/MediAdmin/client_created.html" {
		t.Errorf("got %q", path)
	}

	path, err = ResolveTemplatePath("UnknownSchema", EventClientCreated)
	if err != nil {
		t.Fatalf("fallback default: %v", err)
	}
	if path != "templates/default/client_created.html" {
		t.Errorf("fallback got %q", path)
	}

	path, err = ResolveTemplatePath("MediAdmin", EventLabCreated)
	if err != nil {
		t.Fatalf("lab MediAdmin: %v", err)
	}
	if path != "templates/MediAdmin/lab_created.html" {
		t.Errorf("lab path got %q", path)
	}

	path, err = ResolveTemplatePath("MediAdmin", EventEmployeeCreated)
	if err != nil {
		t.Fatalf("employee MediAdmin: %v", err)
	}
	if path != "templates/MediAdmin/employee_created.html" {
		t.Errorf("employee path got %q", path)
	}

	path, err = ResolveTemplatePath("MediAdmin", EventForgotPassword)
	if err != nil {
		t.Fatalf("forgot password MediAdmin: %v", err)
	}
	if path != "templates/MediAdmin/forgot_password.html" {
		t.Errorf("forgot password path got %q", path)
	}
}

func TestRenderEmployeeCreated_MediAdmin(t *testing.T) {
	html, err := RenderEmployeeCreated("MediAdmin", EmployeeCreatedData{
		FullName:            "Priya Sharma",
		Username:            "9876543210",
		GeneratePasswordURL: "https://ops.urmediconnect.com/reset-password?token=abc%2B",
		PortalURL:           "https://ops.urmediconnect.com/",
		LogoURL:             "https://urmediconnect.com/img/logo.jpeg",
		SupportPhone:        "+91 7411558079",
		SupportEmail:        "support@urmediconnect.com",
		Year:                2026,
	})
	if err != nil {
		t.Fatalf("RenderEmployeeCreated MediAdmin: %v", err)
	}
	for _, want := range []string{
		"Priya Sharma",
		"9876543210",
		"reset-password?token=abc%2B",
		"https://ops.urmediconnect.com/",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("MediAdmin employee HTML missing %q", want)
		}
	}
}

func TestRenderLabCreated_MediAdmin(t *testing.T) {
	html, err := RenderLabCreated("MediAdmin", LabCreatedData{
		LabName:             "City Diagnostics",
		Username:            "9876543210",
		GeneratePasswordURL: "https://lab.urmediconnect.com/reset-password?token=abc%2B",
		PortalURL:           "https://lab.urmediconnect.com/",
		LogoURL:             "https://urmediconnect.com/img/logo.jpeg",
		SupportPhone:        "+91 7411558079",
		SupportEmail:        "support@urmediconnect.com",
		Year:                2026,
	})
	if err != nil {
		t.Fatalf("RenderLabCreated MediAdmin: %v", err)
	}
	for _, want := range []string{
		"City Diagnostics",
		"9876543210",
		"reset-password?token=abc%2B",
		"https://lab.urmediconnect.com/",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("MediAdmin lab HTML missing %q", want)
		}
	}
}

func TestRenderForgotPassword_MediAdmin(t *testing.T) {
	html, err := RenderForgotPassword("MediAdmin", ForgotPasswordData{
		DisplayName:         "Acme Industries",
		Username:            "9490948334",
		GeneratePasswordURL: "https://ops.urmediconnect.com/reset-password?token=abc%2B",
		PortalURL:           "https://ops.urmediconnect.com/",
		LogoURL:             "https://urmediconnect.com/img/logo.jpeg",
		SupportPhone:        "+91 7411558079",
		SupportEmail:        "support@urmediconnect.com",
		Year:                2026,
	})
	if err != nil {
		t.Fatalf("RenderForgotPassword MediAdmin: %v", err)
	}
	for _, want := range []string{
		"Acme Industries",
		"9490948334",
		"Reset your password",
		"reset-password?token=abc%2B",
		"https://ops.urmediconnect.com/",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("MediAdmin forgot password HTML missing %q", want)
		}
	}
	if strings.Contains(html, "MedLyfe Health") {
		t.Error("MediAdmin forgot password should not use MedLyfe branding")
	}
}

func TestRenderForgotPassword_MedLyfe(t *testing.T) {
	html, err := RenderForgotPassword("MedLyfe", ForgotPasswordData{
		DisplayName:         "Priya Sharma",
		Username:            "9876543210",
		GeneratePasswordURL: "https://client.medlyfehealth.com/reset-password?token=abc%2B",
		PortalURL:           "https://client.medlyfehealth.com/",
		LinkExpiry:          "5 minutes",
		Year:                2026,
	})
	if err != nil {
		t.Fatalf("RenderForgotPassword MedLyfe: %v", err)
	}
	for _, want := range []string{
		"Dear <strong>Priya Sharma</strong>",
		"reset-password?token=abc%2B",
		"5 minutes",
		"Reset My Password",
		"MedLyfe Health",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("MedLyfe forgot password HTML missing %q", want)
		}
	}
	if strings.Contains(html, "[USER_NAME]") || strings.Contains(html, "[RESET_PASSWORD_LINK]") || strings.Contains(html, "[LINK_EXPIRY]") {
		t.Error("MedLyfe forgot password still has unresolved placeholders")
	}
	if strings.Contains(html, "UrMediconnect") {
		t.Error("MedLyfe forgot password should not use UrMediconnect branding")
	}
}

func TestResolveTemplatePath_MedLyfeForgotPassword(t *testing.T) {
	path, err := ResolveTemplatePath("MedLyfe", EventForgotPassword)
	if err != nil {
		t.Fatalf("forgot password MedLyfe: %v", err)
	}
	if path != "templates/MedLyfe/forgot_password.html" {
		t.Errorf("forgot password path got %q", path)
	}
}

func TestResolveTemplatePath_MedLyfeDBAlias(t *testing.T) {
	for _, schema := range []string{"MedLyfe", "MedLyfeDB", "medlyfedb"} {
		path, err := ResolveTemplatePath(schema, EventAppointmentScheduled)
		if err != nil {
			t.Fatalf("ResolveTemplatePath(%q, appointment_scheduled): %v", schema, err)
		}
		if path != "templates/MedLyfe/appointment_scheduled.html" {
			t.Errorf("schema %q path got %q", schema, path)
		}
	}
}

func TestRenderAppointmentScheduled_MedLyfeDB(t *testing.T) {
	html, err := RenderAppointmentScheduled("MedLyfeDB", AppointmentScheduledData{
		CandidateName:   "Rahul Sharma",
		AppointmentDate: "15-12-2026",
		AppointmentTime: "10:30 AM",
		PackageName:     "Executive Health Checkup",
		Tests:           []string{"CBC", "Lipid Profile", "Fasting Blood Sugar"},
		Year:            2026,
	})
	if err != nil {
		t.Fatalf("RenderAppointmentScheduled MedLyfeDB: %v", err)
	}
	for _, want := range []string{
		"MedLyfe Health",
		"Dear <strong>Rahul Sharma</strong>",
		"15-12-2026",
		"10:30 AM",
		"Executive Health Checkup",
		"Test Details:",
		"CBC",
		"Lipid Profile",
		"Fasting Blood Sugar",
		"Please arrive 10-15 minutes before your scheduled appointment time and carry a valid photo ID proof.",
		"If fasting is required for any tests included in your package, kindly ensure you follow the necessary instructions before your appointment.",
		"For any queries or assistance, please feel free to contact us.",
		"Team MedLyfe Health",
		"9082040325",
		"Operation.team@medlyfehealth.com",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("MedLyfeDB appointment HTML missing %q", want)
		}
	}
	if strings.Contains(html, "{{") || strings.Contains(html, "}}") {
		t.Error("MedLyfeDB appointment HTML still contains unresolved template braces")
	}
}

func TestRenderAppointmentScheduled_EscapesHTMLAndHandlesEmptyTests(t *testing.T) {
	html, err := RenderAppointmentScheduled("MedLyfeDB", AppointmentScheduledData{
		CandidateName:   `<script>alert("xss")</script>`,
		AppointmentDate: "15-12-2026",
		AppointmentTime: "09:00 AM",
		PackageName:     `Basic & <Check>`,
		Tests:           nil,
		Year:            2026,
	})
	if err != nil {
		t.Fatalf("RenderAppointmentScheduled: %v", err)
	}
	if strings.Contains(html, "<script>") {
		t.Error("HTML output must escape untrusted script tags")
	}
	if !strings.Contains(html, "&lt;script&gt;") {
		t.Error("expected escaped candidate name in HTML")
	}
	if !strings.Contains(html, "As per selected package.") {
		t.Error("expected fallback text when tests list is empty")
	}
}

func TestResolveTemplatePath_MedLyfeDBLabAppointment(t *testing.T) {
	for _, schema := range []string{"MedLyfe", "MedLyfeDB", "medlyfedb"} {
		path, err := ResolveTemplatePath(schema, EventLabAppointmentScheduled)
		if err != nil {
			t.Fatalf("ResolveTemplatePath(%q, lab_appointment_scheduled): %v", schema, err)
		}
		if path != "templates/MedLyfe/lab_appointment_scheduled.html" {
			t.Errorf("schema %q path got %q", schema, path)
		}
	}
}

func TestRenderLabAppointmentScheduled_MedLyfeDB(t *testing.T) {
	html, err := RenderLabAppointmentScheduled("MedLyfeDB", LabAppointmentScheduledData{
		CandidateName:   "Rahul Sharma",
		AppointmentDate: "03-12-2026",
		AppointmentTime: "10:30 AM",
		GoogleLink:      "https://maps.google.com/?q=12.9716,77.5946",
		PackageName:     "Executive Health Checkup",
		Tests:           []string{"CBC", "Lipid Profile"},
		Year:            2026,
	})
	if err != nil {
		t.Fatalf("RenderLabAppointmentScheduled MedLyfeDB: %v", err)
	}
	for _, want := range []string{
		"MedLyfe Health",
		"Dear <strong>Team</strong>,",
		"Kindly note the appointment details for the following candidate:",
		"Rahul Sharma",
		"03-12-2026",
		"10:30 AM",
		"https://maps.google.com/?q=12.9716,77.5946",
		"Executive Health Checkup",
		"Test Details:",
		"CBC",
		"Lipid Profile",
		"Kindly arrange the required resources and ensure smooth sample collection as per the scheduled appointment. Share the report on MedLyfe Health portal.",
		"For any clarification, please contact us.",
		"Best Regards,",
		"Team MedLyfe Health",
		"9082040325",
		"Operation.team@medlyfehealth.com",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("MedLyfeDB lab appointment HTML missing %q", want)
		}
	}
	if strings.Contains(html, "{{") || strings.Contains(html, "}}") {
		t.Error("MedLyfeDB lab appointment HTML still contains unresolved template braces")
	}
}

func TestRenderLabAppointmentScheduled_EscapesHTMLAndEmptyGoogleLink(t *testing.T) {
	html, err := RenderLabAppointmentScheduled("MedLyfeDB", LabAppointmentScheduledData{
		CandidateName:   `<script>alert("xss")</script>`,
		AppointmentDate: "03-12-2026",
		AppointmentTime: "11:00 AM",
		GoogleLink:      "",
		PackageName:     "Basic",
		Tests:           nil,
		Year:            2026,
	})
	if err != nil {
		t.Fatalf("RenderLabAppointmentScheduled: %v", err)
	}
	if strings.Contains(html, "<script>") {
		t.Error("HTML output must escape untrusted script tags")
	}
	if !strings.Contains(html, "&lt;script&gt;") {
		t.Error("expected escaped candidate name in HTML")
	}
	if !strings.Contains(html, ">N/A<") {
		t.Error("expected N/A fallback when GoogleLink is empty")
	}
}
