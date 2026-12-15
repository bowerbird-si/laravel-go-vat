// Country data from ibericode/vat v2.2.2 (MIT), derived from Symfony 6.3 Intl
// Resources/data/regions/en.php (MIT) and ICU 74.1 (Unicode-3.0).
package vat

import (
	"iter"
	"slices"
	"strings"
)

// Country holds an ISO country code and its English name.
// PHP equivalent: one entry in Countries.
type Country struct {
	// Code is the country or territory code.
	Code string
	// Name is the English country or territory name.
	Name string
}

var countryList = [...]Country{
	{"AD", "Andorra"},
	{"AE", "United Arab Emirates"},
	{"AF", "Afghanistan"},
	{"AG", "Antigua & Barbuda"},
	{"AI", "Anguilla"},
	{"AL", "Albania"},
	{"AM", "Armenia"},
	{"AO", "Angola"},
	{"AQ", "Antarctica"},
	{"AR", "Argentina"},
	{"AS", "American Samoa"},
	{"AT", "Austria"},
	{"AU", "Australia"},
	{"AW", "Aruba"},
	{"AX", "Åland Islands"},
	{"AZ", "Azerbaijan"},
	{"BA", "Bosnia & Herzegovina"},
	{"BB", "Barbados"},
	{"BD", "Bangladesh"},
	{"BE", "Belgium"},
	{"BF", "Burkina Faso"},
	{"BG", "Bulgaria"},
	{"BH", "Bahrain"},
	{"BI", "Burundi"},
	{"BJ", "Benin"},
	{"BL", "St. Barthélemy"},
	{"BM", "Bermuda"},
	{"BN", "Brunei"},
	{"BO", "Bolivia"},
	{"BQ", "Caribbean Netherlands"},
	{"BR", "Brazil"},
	{"BS", "Bahamas"},
	{"BT", "Bhutan"},
	{"BV", "Bouvet Island"},
	{"BW", "Botswana"},
	{"BY", "Belarus"},
	{"BZ", "Belize"},
	{"CA", "Canada"},
	{"CC", "Cocos (Keeling) Islands"},
	{"CD", "Congo - Kinshasa"},
	{"CF", "Central African Republic"},
	{"CG", "Congo - Brazzaville"},
	{"CH", "Switzerland"},
	{"CI", "Côte d’Ivoire"},
	{"CK", "Cook Islands"},
	{"CL", "Chile"},
	{"CM", "Cameroon"},
	{"CN", "China"},
	{"CO", "Colombia"},
	{"CR", "Costa Rica"},
	{"CU", "Cuba"},
	{"CV", "Cape Verde"},
	{"CW", "Curaçao"},
	{"CX", "Christmas Island"},
	{"CY", "Cyprus"},
	{"CZ", "Czechia"},
	{"DE", "Germany"},
	{"DJ", "Djibouti"},
	{"DK", "Denmark"},
	{"DM", "Dominica"},
	{"DO", "Dominican Republic"},
	{"DZ", "Algeria"},
	{"EC", "Ecuador"},
	{"EE", "Estonia"},
	{"EG", "Egypt"},
	{"EH", "Western Sahara"},
	{"ER", "Eritrea"},
	{"ES", "Spain"},
	{"ET", "Ethiopia"},
	{"FI", "Finland"},
	{"FJ", "Fiji"},
	{"FK", "Falkland Islands"},
	{"FM", "Micronesia"},
	{"FO", "Faroe Islands"},
	{"FR", "France"},
	{"GA", "Gabon"},
	{"GB", "United Kingdom"},
	{"GD", "Grenada"},
	{"GE", "Georgia"},
	{"GF", "French Guiana"},
	{"GG", "Guernsey"},
	{"GH", "Ghana"},
	{"GI", "Gibraltar"},
	{"GL", "Greenland"},
	{"GM", "Gambia"},
	{"GN", "Guinea"},
	{"GP", "Guadeloupe"},
	{"GQ", "Equatorial Guinea"},
	{"GR", "Greece"},
	{"GS", "South Georgia & South Sandwich Islands"},
	{"GT", "Guatemala"},
	{"GU", "Guam"},
	{"GW", "Guinea-Bissau"},
	{"GY", "Guyana"},
	{"HK", "Hong Kong SAR China"},
	{"HM", "Heard & McDonald Islands"},
	{"HN", "Honduras"},
	{"HR", "Croatia"},
	{"HT", "Haiti"},
	{"HU", "Hungary"},
	{"ID", "Indonesia"},
	{"IE", "Ireland"},
	{"IL", "Israel"},
	{"IM", "Isle of Man"},
	{"IN", "India"},
	{"IO", "British Indian Ocean Territory"},
	{"IQ", "Iraq"},
	{"IR", "Iran"},
	{"IS", "Iceland"},
	{"IT", "Italy"},
	{"JE", "Jersey"},
	{"JM", "Jamaica"},
	{"JO", "Jordan"},
	{"JP", "Japan"},
	{"KE", "Kenya"},
	{"KG", "Kyrgyzstan"},
	{"KH", "Cambodia"},
	{"KI", "Kiribati"},
	{"KM", "Comoros"},
	{"KN", "St. Kitts & Nevis"},
	{"KP", "North Korea"},
	{"KR", "South Korea"},
	{"KW", "Kuwait"},
	{"KY", "Cayman Islands"},
	{"KZ", "Kazakhstan"},
	{"LA", "Laos"},
	{"LB", "Lebanon"},
	{"LC", "St. Lucia"},
	{"LI", "Liechtenstein"},
	{"LK", "Sri Lanka"},
	{"LR", "Liberia"},
	{"LS", "Lesotho"},
	{"LT", "Lithuania"},
	{"LU", "Luxembourg"},
	{"LV", "Latvia"},
	{"LY", "Libya"},
	{"MA", "Morocco"},
	{"MC", "Monaco"},
	{"MD", "Moldova"},
	{"ME", "Montenegro"},
	{"MF", "St. Martin"},
	{"MG", "Madagascar"},
	{"MH", "Marshall Islands"},
	{"MK", "North Macedonia"},
	{"ML", "Mali"},
	{"MM", "Myanmar (Burma)"},
	{"MN", "Mongolia"},
	{"MO", "Macao SAR China"},
	{"MP", "Northern Mariana Islands"},
	{"MQ", "Martinique"},
	{"MR", "Mauritania"},
	{"MS", "Montserrat"},
	{"MT", "Malta"},
	{"MU", "Mauritius"},
	{"MV", "Maldives"},
	{"MW", "Malawi"},
	{"MX", "Mexico"},
	{"MY", "Malaysia"},
	{"MZ", "Mozambique"},
	{"NA", "Namibia"},
	{"NC", "New Caledonia"},
	{"NE", "Niger"},
	{"NF", "Norfolk Island"},
	{"NG", "Nigeria"},
	{"NI", "Nicaragua"},
	{"NL", "Netherlands"},
	{"NO", "Norway"},
	{"NP", "Nepal"},
	{"NR", "Nauru"},
	{"NU", "Niue"},
	{"NZ", "New Zealand"},
	{"OM", "Oman"},
	{"PA", "Panama"},
	{"PE", "Peru"},
	{"PF", "French Polynesia"},
	{"PG", "Papua New Guinea"},
	{"PH", "Philippines"},
	{"PK", "Pakistan"},
	{"PL", "Poland"},
	{"PM", "St. Pierre & Miquelon"},
	{"PN", "Pitcairn Islands"},
	{"PR", "Puerto Rico"},
	{"PS", "Palestinian Territories"},
	{"PT", "Portugal"},
	{"PW", "Palau"},
	{"PY", "Paraguay"},
	{"QA", "Qatar"},
	{"RE", "Réunion"},
	{"RO", "Romania"},
	{"RS", "Serbia"},
	{"RU", "Russia"},
	{"RW", "Rwanda"},
	{"SA", "Saudi Arabia"},
	{"SB", "Solomon Islands"},
	{"SC", "Seychelles"},
	{"SD", "Sudan"},
	{"SE", "Sweden"},
	{"SG", "Singapore"},
	{"SH", "St. Helena"},
	{"SI", "Slovenia"},
	{"SJ", "Svalbard & Jan Mayen"},
	{"SK", "Slovakia"},
	{"SL", "Sierra Leone"},
	{"SM", "San Marino"},
	{"SN", "Senegal"},
	{"SO", "Somalia"},
	{"SR", "Suriname"},
	{"SS", "South Sudan"},
	{"ST", "São Tomé & Príncipe"},
	{"SV", "El Salvador"},
	{"SX", "Sint Maarten"},
	{"SY", "Syria"},
	{"SZ", "Eswatini"},
	{"TC", "Turks & Caicos Islands"},
	{"TD", "Chad"},
	{"TF", "French Southern Territories"},
	{"TG", "Togo"},
	{"TH", "Thailand"},
	{"TJ", "Tajikistan"},
	{"TK", "Tokelau"},
	{"TL", "Timor-Leste"},
	{"TM", "Turkmenistan"},
	{"TN", "Tunisia"},
	{"TO", "Tonga"},
	{"TR", "Türkiye"},
	{"TT", "Trinidad & Tobago"},
	{"TV", "Tuvalu"},
	{"TW", "Taiwan"},
	{"TZ", "Tanzania"},
	{"UA", "Ukraine"},
	{"UG", "Uganda"},
	{"UM", "U.S. Outlying Islands"},
	{"US", "United States"},
	{"UY", "Uruguay"},
	{"UZ", "Uzbekistan"},
	{"VA", "Vatican City"},
	{"VC", "St. Vincent & Grenadines"},
	{"VE", "Venezuela"},
	{"VG", "British Virgin Islands"},
	{"VI", "U.S. Virgin Islands"},
	{"VN", "Vietnam"},
	{"VU", "Vanuatu"},
	{"WF", "Wallis & Futuna"},
	{"WS", "Samoa"},
	{"XI", "Northern Ireland"},
	{"YE", "Yemen"},
	{"YT", "Mayotte"},
	{"ZA", "South Africa"},
	{"ZM", "Zambia"},
	{"ZW", "Zimbabwe"},
}

var euCountryCodes = [...]string{
	"AT", "AX", "BE", "BG", "CY", "CZ", "DE", "DK", "EE", "ES",
	"FI", "FR", "GF", "GP", "GR", "HU", "HR", "IE", "IT", "LT",
	"LU", "LV", "MT", "MQ", "NL", "PL", "PT", "RE", "RO", "SE",
	"SI", "SK", "XI", "YT",
}

// Countries provides immutable country data. Its zero value is ready to use.
// PHP equivalent: Countries.
type Countries struct{}

// NewCountries returns a country directory. PHP equivalent: Countries::__construct.
func NewCountries() Countries { return Countries{} }

// HasCountryCode reports whether code is in the directory.
// PHP equivalent: Countries::hasCountryCode.
func (c Countries) HasCountryCode(code string) bool {
	_, ok := c.Lookup(code)
	return ok
}

// Name returns the country name or ErrInvalidCountryCode.
// PHP equivalent: Countries::offsetGet.
func (c Countries) Name(code string) (string, error) {
	name, ok := c.Lookup(code)
	if !ok {
		return "", ErrInvalidCountryCode
	}
	return name, nil
}

// Lookup returns a country name and whether the code was found.
// PHP equivalent: Countries::offsetExists and Countries::offsetGet.
func (Countries) Lookup(code string) (string, bool) {
	i, ok := slices.BinarySearchFunc(countryList[:], code, func(country Country, code string) int {
		return strings.Compare(country.Code, code)
	})
	if !ok {
		return "", false
	}
	return countryList[i].Name, true
}

// All iterates over country codes and names in upstream order.
// PHP equivalent: Countries' Iterator implementation.
func (Countries) All() iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		for _, country := range countryList {
			if !yield(country.Code, country.Name) {
				return
			}
		}
	}
}

// List returns a copy of the country directory.
// PHP equivalent: iterating Countries.
func (Countries) List() []Country { return slices.Clone(countryList[:]) }

// Len returns the number of entries in the country directory.
func (Countries) Len() int { return len(countryList) }

// CountryCodesInEU returns a copy of the upstream EU VAT territory list.
// PHP equivalent: Countries::getCountryCodesInEU.
func (Countries) CountryCodesInEU() []string { return slices.Clone(euCountryCodes[:]) }

// IsCountryCodeInEU reports whether code is in the upstream EU VAT territory list.
// PHP equivalent: Countries::isCountryCodeInEU.
func (Countries) IsCountryCodeInEU(code string) bool {
	return slices.Contains(euCountryCodes[:], code)
}

// HasCountryCode reports whether code is in the directory.
// PHP equivalent: Countries::hasCountryCode.
func HasCountryCode(code string) bool { return (Countries{}).HasCountryCode(code) }

// CountryName returns the name associated with code or ErrInvalidCountryCode.
// PHP equivalent: Countries::offsetGet.
func CountryName(code string) (string, error) { return (Countries{}).Name(code) }

// LookupCountry returns the name associated with code and whether it exists.
// PHP equivalent: Countries::offsetExists and Countries::offsetGet.
func LookupCountry(code string) (string, bool) { return (Countries{}).Lookup(code) }

// CountryCodesInEU returns a copy of the upstream EU VAT territory list.
// PHP equivalent: Countries::getCountryCodesInEU.
func CountryCodesInEU() []string { return (Countries{}).CountryCodesInEU() }

// IsCountryCodeInEU reports whether code is in the upstream EU VAT territory list.
// PHP equivalent: Countries::isCountryCodeInEU.
func IsCountryCodeInEU(code string) bool { return (Countries{}).IsCountryCodeInEU(code) }
