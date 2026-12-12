package profile_created

import (
	"context"
	"encoding/json"
	"fmt"

	"devconnectrelations/internal/domain/city"
	"devconnectrelations/internal/domain/profile"
	"devconnectrelations/internal/domain/stack"

	"github.com/segmentio/kafka-go"
)

type createdProfileProjector interface {
	Project(context.Context, profile.Profile, city.City, []stack.Stack) error
}

type KafkaProfileCreatedConsumer struct {
	reader    *kafka.Reader
	projector createdProfileProjector
}

func NewKafkaProfileCreatedConsumer(brokers []string, topic, groupID string, projector createdProfileProjector) *KafkaProfileCreatedConsumer {
	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers: brokers,
		Topic:   topic,
		GroupID: groupID,
	})
	return &KafkaProfileCreatedConsumer{reader: reader, projector: projector}
}

func (c *KafkaProfileCreatedConsumer) Consume(ctx context.Context) error {
	fmt.Println("Kafka profile consumer started for topic:", c.reader.Config().Topic)
	for {
		m, err := c.reader.ReadMessage(ctx)
		if err != nil {
			return err
		}

		if err := c.projectMessage(ctx, m.Value); err != nil {
			fmt.Printf("Kafka profile projection failed (partition=%d offset=%d): %v\n", m.Partition, m.Offset, err)
		}
	}
}

func (c *KafkaProfileCreatedConsumer) projectMessage(ctx context.Context, payload []byte) error {
	var event CreatedProfileEvent
	if err := json.Unmarshal(payload, &event); err != nil {
		return fmt.Errorf("decode profile-created event: %w", err)
	}

	p, err := profile.NewProfile(event.Id, event.Name)
	if err != nil {
		return fmt.Errorf("invalid profile-created event: %w", err)
	}
	stacks := make([]stack.Stack, 0, len(event.Stack))
	for _, name := range event.Stack {
		s, err := stack.NewStack(name)
		if err != nil {
			return fmt.Errorf("invalid stack in profile-created event: %w", err)
		}
		stacks = append(stacks, *s)
	}
	return c.projector.Project(ctx, *p, *city.NewCity(event.City, event.Country, event.State), stacks)
}
