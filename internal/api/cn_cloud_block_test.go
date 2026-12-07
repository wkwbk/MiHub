package api

import "testing"

func TestIsDomesticCloudGeo(t *testing.T) {
	cases := []struct {
		name string
		geo  ipGeoInfo
		want bool
	}{
		{
			name: "Tencent Cloud Shenzhen CN AS45090",
			geo: ipGeoInfo{
				CountryCode: "CN",
				Country:     "China",
				City:        "Shenzhen",
				ASN:         "AS45090",
				ISP:         "Shenzhen Tencent Computer Systems Company Limited",
			},
			want: true,
		},
		{
			name: "Alibaba Cloud CN AS37963",
			geo: ipGeoInfo{
				CountryCode: "CN",
				ASN:         "AS37963",
				ISP:         "Hangzhou Alibaba Advertising Co.,Ltd.",
			},
			want: true,
		},
		{
			name: "Huawei Cloud CN AS136907",
			geo: ipGeoInfo{
				CountryCode: "CN",
				ASN:         "AS136907",
				ISP:         "Huawei Cloud",
			},
			want: true,
		},
		{
			name: "Unknown CN ASN with cloud ISP keyword",
			geo: ipGeoInfo{
				CountryCode: "CN",
				ASN:         "AS999999",
				ISP:         "Some Tencent Cloud Computing Co.",
			},
			want: true,
		},
		{
			name: "China Telecom residential AS4134 must NOT be blocked",
			geo: ipGeoInfo{
				CountryCode: "CN",
				ASN:         "AS4134",
				ISP:         "China Telecom",
				Org:         "CHINANET-BACKBONE",
			},
			want: false,
		},
		{
			name: "China Unicom residential AS4837 must NOT be blocked",
			geo: ipGeoInfo{
				CountryCode: "CN",
				ASN:         "AS4837",
				ISP:         "China Unicom",
			},
			want: false,
		},
		{
			name: "China Mobile residential AS9808 must NOT be blocked",
			geo: ipGeoInfo{
				CountryCode: "CN",
				ASN:         "AS9808",
				ISP:         "China Mobile",
			},
			want: false,
		},
		{
			name: "Overseas Tencent Cloud HK AS132203 must NOT be blocked",
			geo: ipGeoInfo{
				CountryCode: "HK",
				ASN:         "AS132203",
				ISP:         "Tencent Building, Kejizhongyi Avenue",
			},
			want: false,
		},
		{
			name: "Overseas Alibaba Cloud SG AS45102 must NOT be blocked",
			geo: ipGeoInfo{
				CountryCode: "SG",
				ASN:         "AS45102",
				ISP:         "Alibaba (US) Technology Co., Ltd.",
			},
			want: false,
		},
		{
			name: "US Cloudflare/AWS must NOT be blocked",
			geo: ipGeoInfo{
				CountryCode: "US",
				ASN:         "AS13335",
				ISP:         "Cloudflare, Inc.",
			},
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isDomesticCloudGeo(tc.geo); got != tc.want {
				t.Fatalf("isDomesticCloudGeo(%+v) = %v, want %v", tc.geo, got, tc.want)
			}
		})
	}
}
