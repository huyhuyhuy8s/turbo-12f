package ui

import (
	"os"
	"path/filepath"
	"testing"

	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

func sampleTheme(bg, surface, text, muted, primary, secondary, accent string) rolecontext.MockTheme {
	return rolecontext.MockTheme{Background: bg, Surface: surface, Text: text, Muted: muted, Primary: primary, Secondary: secondary, Accent: accent}
}

func countdownSpec() rolecontext.MockUISpec {
	return rolecontext.MockUISpec{
		Template: rolecontext.TemplateCountdown, Mood: "festive", Font: "display", Brand: "Midnight 2027",
		Theme: sampleTheme("#12062b", "#24104d", "#fff7e0", "#c9b8ff", "#fbbf24", "#ec4899", "#7c3aed"),
		Screens: []rolecontext.MockScreen{
			{ID: "home", Name: "Countdown", Eyebrow: "New Year's Eve", Headline: "Welcome 2027", Tagline: "Count down with us at the harbour.", Cta: "Reserve a spot", Target: "2027-01-01T00:00:00",
				Items: []rolecontext.MockItem{
					{Title: "Doors open", Text: "Warm drinks and music on the quay", Meta: "21:00"},
					{Title: "Fireworks", Text: "Over the harbour", Meta: "00:00"},
					{Title: "Toast", Text: "Sparkling cider for everyone", Meta: "00:05"},
					{Title: "Party", Text: "Dancing until dawn", Meta: "01:00"},
				}},
			{ID: "rsvp", Name: "RSVP", Headline: "Reserve your spot", Cta: "Send reservation",
				Items: []rolecontext.MockItem{{Title: "Name", Meta: "Ana Silva"}, {Title: "Guests", Meta: "2"}, {Title: "Message", Text: "Anything we should know"}}},
		},
	}
}

func landingSpec() rolecontext.MockUISpec {
	return rolecontext.MockUISpec{
		Template: rolecontext.TemplateLanding, Mood: "calm", Font: "sans", Brand: "Quiet Notes",
		Theme: sampleTheme("#f8fafc", "#ffffff", "#0f172a", "#475569", "#2563eb", "#7c3aed", "#d97706"),
		Screens: []rolecontext.MockScreen{
			{ID: "home", Name: "Home", Eyebrow: "Notes for people who think in lists", Headline: "Write it once. Find it in a second.", Tagline: "Quiet Notes keeps every note, checklist and clipping in one searchable place, on every device.", Cta: "Start free",
				Items: []rolecontext.MockItem{
					{Title: "Search that understands you", Text: "Type a word, a date or a person and every note that mentions it appears as you type."},
					{Title: "Checklists that carry over", Text: "Unfinished items roll into tomorrow so nothing is dropped."},
					{Title: "Shared with one tap", Text: "Send a note as a link; people read it without an account."},
				}},
			{ID: "pricing", Name: "Pricing", Headline: "Pick how much room you need", Cta: "Choose a plan",
				Items: []rolecontext.MockItem{
					{Title: "Personal", Text: "One person, unlimited notes", Meta: "$0 per month"},
					{Title: "Plus", Text: "Sync on five devices and attachments", Meta: "$6 per month"},
					{Title: "Team", Text: "Shared notebooks with roles", Meta: "$12 per month"},
				}},
		},
	}
}

func portfolioSpec() rolecontext.MockUISpec {
	return rolecontext.MockUISpec{
		Template: rolecontext.TemplatePortfolio, Mood: "elegant", Font: "serif", Brand: "Mara Lindqvist",
		Theme: sampleTheme("#faf7f2", "#ffffff", "#1c1917", "#57534e", "#9a3412", "#78350f", "#b45309"),
		Screens: []rolecontext.MockScreen{
			{ID: "work", Name: "Work", Eyebrow: "Product designer", Headline: "Interfaces for things people use every day", Tagline: "Six years of calm, legible software for health, travel and small business.", Cta: "Get in touch",
				Items: []rolecontext.MockItem{
					{Title: "Clinic booking", Text: "A booking flow that cut phone calls by half", Meta: "2025"},
					{Title: "Rail companion", Text: "Journey planning for a regional railway", Meta: "2024"},
					{Title: "Shopkeeper", Text: "Inventory for independent bakeries", Meta: "2024"},
					{Title: "Field notes", Text: "A reading app for naturalists", Meta: "2022"},
				}},
			{ID: "case-study", Name: "Clinic booking", Eyebrow: "Case study · 2025", Headline: "Clinic booking", Tagline: "Patients booked by phone, and the front desk spent most of the day on it. We rebuilt the flow around the three questions people actually ask.", Cta: "Next project",
				Items: []rolecontext.MockItem{
					{Title: "Role", Text: "Lead designer"}, {Title: "Team", Text: "Two designers, three engineers"}, {Title: "Timeline", Text: "Four months"}, {Title: "Result", Text: "Phone bookings down 52%"},
				}},
			{ID: "contact", Name: "Contact", Headline: "Say hello", Cta: "Send message",
				Items: []rolecontext.MockItem{{Title: "Name", Meta: "Your name"}, {Title: "Email", Meta: "you@example.com"}, {Title: "Message", Text: "What would you like to make?"}}},
		},
	}
}

func shopSpec() rolecontext.MockUISpec {
	return rolecontext.MockUISpec{
		Template: rolecontext.TemplateEcommerce, Mood: "warm", Font: "sans", Brand: "Corner Bakery",
		Theme: sampleTheme("#fffbf5", "#ffffff", "#1c1917", "#57534e", "#9a3412", "#78350f", "#d97706"),
		Screens: []rolecontext.MockScreen{
			{ID: "products", Name: "Products", Eyebrow: "Free delivery over $40", Headline: "Fresh from the oven", Tagline: "Order by 6pm for the next morning.", Cta: "View cart",
				Items: []rolecontext.MockItem{
					{Title: "Country sourdough", Text: "Long ferment, crisp crust", Meta: "$8"},
					{Title: "Butter croissant", Text: "Laminated by hand, six layers of folds", Meta: "$4"},
					{Title: "Rye loaf", Text: "Dense, sweet and dark", Meta: "$9"},
					{Title: "Pear galette", Text: "Orchard pears and brown butter", Meta: "$14"},
					{Title: "Cardamom bun", Text: "Swedish style, pearl sugar", Meta: "$5"},
					{Title: "Seeded baguette", Text: "Baked twice a day", Meta: "$6"},
				}},
			{ID: "product", Name: "Product", Eyebrow: "Bread", Headline: "Country sourdough", Tagline: "A slow-fermented loaf with an open crumb and a crackling crust, baked every morning before seven.", Cta: "Add to cart",
				Items: []rolecontext.MockItem{
					{Title: "Price", Meta: "$8"}, {Title: "Weight", Text: "800 g"}, {Title: "Ingredients", Text: "Flour, water, salt, sourdough starter"}, {Title: "Pick-up", Text: "Ready from 7:30 tomorrow"},
				}},
			{ID: "cart", Name: "Cart", Headline: "Your cart", Cta: "Check out",
				Items: []rolecontext.MockItem{
					{Title: "Country sourdough", Text: "1 loaf", Meta: "$8"}, {Title: "Butter croissant", Text: "2 pieces", Meta: "$8"}, {Title: "Pear galette", Text: "1 tart", Meta: "$14"},
				}},
		},
	}
}

func gameSpec() rolecontext.MockUISpec {
	return rolecontext.MockUISpec{
		Template: rolecontext.TemplateGame, Mood: "playful", Font: "rounded", Brand: "Tap Rush",
		Theme: sampleTheme("#0f172a", "#1e293b", "#f8fafc", "#94a3b8", "#22d3ee", "#f472b6", "#facc15"),
		Screens: []rolecontext.MockScreen{
			{ID: "play", Name: "Play", Eyebrow: "Level 1", Headline: "Tap the lit square", Tagline: "Twenty seconds. Every hit scores one point.", Cta: "Start",
				Items: []rolecontext.MockItem{
					{Title: "Ana", Text: "Best this week", Meta: "42"}, {Title: "Bo", Meta: "38"}, {Title: "Cy", Meta: "31"}, {Title: "Di", Meta: "27"},
				}},
			{ID: "levels", Name: "Levels", Headline: "Choose a level", Cta: "Play level",
				Items: []rolecontext.MockItem{{Title: "Warm-up", Text: "Slow squares, no penalty"}, {Title: "Rush", Text: "Faster every five hits"}, {Title: "Marathon", Text: "Sixty seconds"}}},
		},
	}
}

func actionGameSpec() rolecontext.MockUISpec {
	return rolecontext.MockUISpec{
		Template: rolecontext.TemplateGame, Mood: "bold", Font: "display", Brand: "Vanguard X4",
		Theme: sampleTheme("#0b1020", "#131c36", "#f8fafc", "#94a3b8", "#38bdf8", "#f43f5e", "#facc15"),
		Screens: []rolecontext.MockScreen{
			{ID: "title", Name: "Title", Eyebrow: "2D Action Platformer", Headline: "Vanguard X4", Tagline: "Dash, wall-jump, and copy boss weapons across eight stages.", Cta: "Start Mission",
				Items: []rolecontext.MockItem{
					{Title: "Hunter X", Text: "Charged X-Buster and armor upgrades", Meta: "Ranged"},
					{Title: "Hunter Zero", Text: "High-speed Z-Saber melee combos", Meta: "Melee"},
				}},
			{ID: "stage-select", Name: "Stage Select", Eyebrow: "8 Maverick Bosses", Headline: "Select a stage", Tagline: "Defeat each boss to claim its special weapon.", Cta: "Deploy",
				Items: []rolecontext.MockItem{
					{Title: "Web Spider", Text: "Jungle canopy generator", Meta: "Lightning Web"},
					{Title: "Magma Dragoon", Text: "Volcano reactor core", Meta: "Rising Fire"},
					{Title: "Frost Walrus", Text: "Arctic cryo depot", Meta: "Frost Tower"},
					{Title: "Jet Stingray", Text: "Coastal hover highway", Meta: "Ground Hunter"},
				}},
			{ID: "play", Name: "Stage Play", Eyebrow: "Stage 01 · Sky Lagoon", Headline: "Sky Lagoon — Boss Approach", Tagline: "Dash across collapsing bridges and defeat the Maverick guardian.", Cta: "Fire Buster",
				Items: []rolecontext.MockItem{
					{Title: "X-Buster", Text: "Hold to charge plasma shot", Meta: "Weapon"},
					{Title: "Air Dash", Text: "Burst forward mid-jump", Meta: "Move"},
					{Title: "Wall Kick", Text: "Scale vertical shafts", Meta: "Move"},
				}},
			{ID: "controls", Name: "Controls", Headline: "Keybindings & Audio", Cta: "Save controls",
				Items: []rolecontext.MockItem{
					{Title: "Jump / Wall Kick", Text: "Primary jump input", Meta: "Space"},
					{Title: "Fire / Saber", Text: "Hold to charge buster", Meta: "J"},
					{Title: "Dash", Text: "Ground or air dash", Meta: "K"},
				}},
		},
	}
}

func familySpecs() map[string]rolecontext.MockUISpec {
	return map[string]rolecontext.MockUISpec{
		"countdown": countdownSpec(), "landing": landingSpec(), "portfolio": portfolioSpec(), "shop": shopSpec(), "game": gameSpec(), "action-game": actionGameSpec(),
	}
}

func TestWriteMockSamples(t *testing.T) {
	dir := os.Getenv("T12_MOCK_HTML_DIR")
	if dir == "" {
		t.Skip("T12_MOCK_HTML_DIR names the folder the sample pages are written to")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	specs := familySpecs()
	specs["app-planner"], specs["app-bakery"], specs["app-phone"] = plannerMock(), bakeryMock(), func() rolecontext.MockUISpec { s := todoMock(); s.Template = rolecontext.TemplateMobileApp; return s }()
	for name, spec := range specs {
		for _, s := range spec.Screens {
			for _, design := range []string{designCircuit, designPaddock, designBrand} {
				for _, device := range []string{"desktop", "mobile"} {
					doc := renderMockUI(spec, s.ID, device, design, "n", mockNow)
					f := filepath.Join(dir, name+"__"+s.ID+"__"+design+"__"+device+".html")
					if err := os.WriteFile(f, []byte(doc), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
}
