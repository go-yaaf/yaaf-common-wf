package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/go-yaaf/yaaf-common/database"

	"github.com/go-yaaf/yaaf-common-wf/model"
	"github.com/go-yaaf/yaaf-common-wf/store/yaafdb"
	"github.com/go-yaaf/yaaf-common-wf/workflow"
)

type NumberInput struct {
	Value int `json:"value"`
}

func main() {
	db, err := database.NewInMemoryDatabase()
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	store, err := yaafdb.NewStore(db)
	if err != nil {
		log.Fatal(err)
	}
	if err := store.InitDDL(); err != nil {
		log.Fatal(err)
	}

	reg := workflow.NewTaskRegistry()
	reg.MustRegister("math.double", workflow.TypedTask(func(_ context.Context, in NumberInput) (NumberInput, error) {
		return NumberInput{Value: in.Value * 2}, nil
	}))
	reg.MustRegister("math.addTen", workflow.TypedTask(func(_ context.Context, in NumberInput) (NumberInput, error) {
		return NumberInput{Value: in.Value + 10}, nil
	}))

	def, err := workflow.NewBuilder("sequential-math", "Sequential Math").
		Version("1.0").
		AddInitial("start", model.TriggerTypeCodes.MANUAL).
		AddTask("double", "math.double").
		AddTask("add-ten", "math.addTen").
		AddFinal("end").
		Chain("start", "double", "add-ten", "end").
		Build()
	if err != nil {
		log.Fatal(err)
	}

	engine, err := workflow.NewEngine(reg, store)
	if err != nil {
		log.Fatal(err)
	}

	inst, err := engine.Run(context.Background(), def, json.RawMessage(`{"value":7}`))
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("Instance %s (%s) output: %s\n", inst.Id, model.WorkflowStatusCodes.String(inst.Status), string(inst.Output))
}
