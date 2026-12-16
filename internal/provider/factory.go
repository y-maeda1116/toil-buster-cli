package provider

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
)

// Selection はログバックエンドの選択と AWS の接続先。
type Selection struct {
	Provider string
	Region   string
	Profile  string
}

// NewCloudWatchClient は AWS 標準の認証情報チェーン (環境変数 / shared config / --profile) でクライアントを作る。
func NewCloudWatchClient(ctx context.Context, region, profile string) (*cloudwatchlogs.Client, error) {
	var opts []func(*config.LoadOptions) error
	if region != "" {
		opts = append(opts, config.WithRegion(region))
	}
	if profile != "" {
		opts = append(opts, config.WithSharedConfigProfile(profile))
	}
	cfg, err := config.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, err
	}
	return cloudwatchlogs.NewFromConfig(cfg), nil
}

// For はバックエンドを選ぶ。cloudwatch (既定) は AWS SDK、datadog は
// DD_API_KEY / DD_APP_KEY / DD_SITE 環境変数を認証情報として使う。
func For(ctx context.Context, sel Selection, getenv func(string) string) (LogProvider, error) {
	switch sel.Provider {
	case "", "cloudwatch":
		client, err := NewCloudWatchClient(ctx, sel.Region, sel.Profile)
		if err != nil {
			return nil, err
		}
		return NewCloudWatchProvider(client), nil
	case "datadog":
		site := getenv("DD_SITE")
		if site == "" {
			site = "datadoghq.com"
		}
		return NewDatadogProvider(&http.Client{Timeout: 60 * time.Second}, DatadogConfig{
			Site:   site,
			APIKey: getenv("DD_API_KEY"),
			AppKey: getenv("DD_APP_KEY"),
		})
	default:
		return nil, fmt.Errorf("不明な provider: %q (cloudwatch | datadog)", sel.Provider)
	}
}

// NewInsights は Logs Insights 用のクライアントを作る。
func NewInsights(ctx context.Context, region, profile string) (InsightsClient, error) {
	client, err := NewCloudWatchClient(ctx, region, profile)
	if err != nil {
		return nil, err
	}
	return NewInsightsProvider(client), nil
}
