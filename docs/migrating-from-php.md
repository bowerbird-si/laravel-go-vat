# Migrating from PHP

Map `ibericode/vat` v2.2.2 classes, methods, exceptions, and cache settings to `laravel-go-vat`, and review every deliberate difference from PHP.

## API mapping

| PHP (`ibericode/vat` 2.2.2) | Go (`vat` / `laravelvat`) |
| --- | --- |
| `new Countries()` | `vat.NewCountries()` (or package-level helpers) |
| `$countries['NL']` | `countries.Name("NL")` or `vat.CountryName("NL")` |
| `isset($countries['NL'])` / `$countries->hasCountryCode('NL')` | `countries.HasCountryCode("NL")` or `vat.HasCountryCode("NL")` |
| `foreach ($countries as $code => $name)` | `for code, name := range countries.All()` or `countries.List()` |
| `$countries->getCountryCodesInEU()` | `countries.CountryCodesInEU()` or `vat.CountryCodesInEU()` |
| `$countries->isCountryCodeInEU('NL')` | `countries.IsCountryCodeInEU("NL")` or `vat.IsCountryCodeInEU("NL")` |
| `new Validator($client)` | `vat.NewValidator(vat.WithViesClient(client))` |
| `$validator->validateVatNumberFormat($vat)` | `validator.ValidateVATNumberFormat(vatNumber)` or `vat.ValidateVATNumberFormat(vatNumber)` |
| `$validator->validateVatNumber($vat)` | `validator.ValidateVATNumber(ctx, vatNumber)` |
| `$validator->validateCountryCode($code)` | `validator.ValidateCountryCode(code)` or `vat.ValidateCountryCode(code)` |
| `$validator->validateIpAddress($ip)` | `validator.ValidateIPAddress(ip)` or `vat.ValidateIPAddress(ip)` |
| `new Vies\Client($timeout)` | `vat.NewViesClient(vat.WithViesTimeout(d))` |
| `$client->checkVat($cc, $num)` | `client.CheckVAT(ctx, cc, num)` |
| `$client->getInfo($cc, $num)` | `client.GetInfo(ctx, cc, num)` |
| `ViesServiceUnavailableException::isTransientFault($s)` | `vat.IsTransientViesFault(s)` |
| `catch (ViesServiceUnavailableException)` | `errors.Is(err, vat.ErrViesServiceUnavailable)` |
| `catch (ViesException)` | `errors.Is(err, vat.ErrVies)` |
| `Rates::RATE_STANDARD` | `vat.RateStandard` |
| `new Rates($path, $interval, $client)` | `vat.NewRates(vat.WithStoragePath(path), vat.WithRefreshInterval(d), vat.WithRatesClient(client))` |
| `$rates->getRateForCountry('NL', 'reduced')` | `rates.GetRateForCountry(ctx, "NL", vat.RateReduced)` |
| `$rates->getRateForCountryOnDate('NL', $dt, 'standard')` | `rates.GetRateForCountryOnDate(ctx, "NL", dt, vat.RateStandard)` |
| `new IbericodeVatRatesClient()` | `vat.NewIbericodeRatesClient()` |
| `new Geolocator('ip2c.org')` | `vat.NewGeolocator(vat.GeolocationServiceIP2C)` |
| `$geolocator->locateIpAddress($ip)` | `geolocator.LocateIPAddress(ctx, ip)` |

## Before and after

PHP (`ibericode/vat`):

```php
$validator = new Ibericode\Vat\Validator();
$ok = $validator->validateVatNumber('NL000000000B00');

$rates = new Ibericode\Vat\Rates(__DIR__ . '/storage/vat-rates.json');
$rate = $rates->getRateForCountryOnDate('NL', new DateTimeImmutable('2018-01-01'), 'reduced');
```

Go (`laravel-go-vat`):

```go
validator := vat.NewValidator()
ok, err := validator.ValidateVATNumber(ctx, "NL000000000B00")
if err != nil {
	return err
}

rates, err := vat.NewRates(vat.WithStoragePath("storage/vat-rates.json"))
if err != nil {
	return err
}
date := time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC)
rate, err := rates.GetRateForCountryOnDate(ctx, "NL", date, vat.RateReduced)
```

## Deliberate differences from PHP

Every diverged row in [`parity.toml`](../parity.toml) is listed below:

1. **Read-only country registry (`countries.immutable`):** In PHP, `Countries` implements `ArrayAccess` and throws an exception when `offsetSet` or `offsetUnset` is called. In Go, `vat.Countries` exposes only read-only lookup and iteration methods returning copies, so mutation is prevented at compile time.
2. **Trailing newlines rejected in VAT numbers (`validator.vat_format_trailing_newline`):** Go anchors every VAT pattern strictly to full-string boundaries and rejects trailing `\n`, `\r`, and control characters. Call `strings.TrimSpace` in your application before validation if user input may contain surrounding whitespace or newlines.
3. **IP addresses validated before geolocation requests (`geolocation.ip_validation`):** `Geolocator.LocateIPAddress` parses inputs with `netip.ParseAddr` and rejects zone IDs and non-IP strings before building any outbound URL, returning `("", nil)` with no HTTP call. Built-in clients also restrict redirects to the configured origin, validate returned 2-letter uppercase country codes, and return Go errors on transport, cancellation, or response-size failures.
4. **Direct SOAP 1.1 calls without runtime WSDL fetch:** `ViesClient` posts a static SOAP 1.1 envelope directly to the EC VIES endpoint, requires the VIES XML namespace (`urn:ec.europa.eu:taxud:vies:services:checkVat:types`) on response and verdict elements, validates outbound input syntax, checks that returned `<countryCode>` and `<vatNumber>` match the requested VAT number, and validates `<requestDate>` freshness (default ±48 hours) before accepting `valid=true`.

## Migration traps

- **Greece uses `EL` for VAT and `GR` for ISO country codes:** `vat.HasCountryCode("GR")` and `vat.IsCountryCodeInEU("GR")` return `true`, while `vat.ValidateVATNumberFormat("EL000000000")` expects `EL` and rejects `GR000000000` without calling VIES. `laravelvat.Countries("EL")` accepts `EL` and rejects `GR`.
- **Errors are values, not exceptions:** Check `errors.Is(err, vat.ErrViesServiceUnavailable)` before `errors.Is(err, vat.ErrVies)` when deciding whether to retry with backoff. Because transient `*vat.ViesError` values match both sentinels, checking `ErrVies` alone catches all VIES failures.
- **Long-lived Go servers refresh cached rates in memory:** Unlike PHP's per-request `Rates` instance, a singleton `*vat.Rates` tracks when data was loaded and refreshes automatically once `RatesRefreshInterval` elapses, falling back to the cached periods if the remote feed is down.
