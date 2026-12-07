package assignments

import (
 "context"
 "database/sql"
 "fmt"
 "sync"
 "testing"
 "time"

 "campusclaw/backend/internal/auth"
 "campusclaw/backend/internal/jobs"
 "campusclaw/backend/internal/testdb"
)

func fixture(t *testing.T) (*Service, auth.Session, int64) {
 t.Helper()
 pool := testdb.Open(t)
 statements := []string{
  "INSERT INTO classes (id,name) VALUES (1,'A'),(2,'B')",
  "INSERT INTO users (id,username,password_hash,role,class_id) VALUES (1,'teacher','test','teacher',1),(2,'student','test','student',1),(3,'other','test','student',2)",
 }
 for _,q:=range statements { if _,err:=pool.Exec(q);err!=nil{t.Fatal(err)} }
 s:=&Service{DB:pool,Queue:&jobs.Queue{DB:pool},PassScore:60}
 teacher:=auth.Session{UserID:1,ClassID:1,Role:"teacher"}
 a,err:=s.CreateAssignment(context.Background(),teacher,"Question","Answer",time.Now().Add(time.Hour))
 if err!=nil{t.Fatal(err)}
 return s,auth.Session{UserID:2,ClassID:1,Role:"student"},a.ID
}

func scalar(t *testing.T,pool *sql.DB,q string) int {
 t.Helper();var n int;if err:=pool.QueryRow(q).Scan(&n);err!=nil{t.Fatal(err)};return n
}

func TestSubmitRollbackWhenQueueFails(t *testing.T) {
 s,student,id:=fixture(t)
 if _,err:=s.DB.Exec("CREATE TRIGGER reject_jobs BEFORE INSERT ON jobs FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'injected queue failure'");err!=nil{t.Fatal(err)}
 if _,_,err:=s.Submit(context.Background(),student,id,"first answer");err==nil{t.Fatal("expected injected failure")}
 if n:=scalar(t,s.DB,"SELECT COUNT(*) FROM submissions");n!=0{t.Fatalf("orphan submissions after rollback: %d",n)}
}

func TestConcurrentIdenticalSubmissions(t *testing.T) {
 s,student,id:=fixture(t)
 var wg sync.WaitGroup
 results:=make(chan int64,20);errs:=make(chan error,20)
 for i:=0;i<20;i++{wg.Add(1);go func(){defer wg.Done();_,job,err:=s.Submit(context.Background(),student,id,"same answer");if err!=nil{errs<-err}else{results<-job}}()}
 wg.Wait();close(results);close(errs)
 for err:=range errs{t.Error(err)}
 var first int64
 for job:=range results{if first==0{first=job};if job!=first{t.Errorf("duplicate job: %d != %d",job,first)}}
 if n:=scalar(t,s.DB,"SELECT COUNT(*) FROM jobs");n!=1{t.Fatalf("want one job, got %d",n)}
}

func TestFailedOverwriteKeepsPreviousAnswer(t *testing.T) {
 s,student,id:=fixture(t)
 if _,_,err:=s.Submit(context.Background(),student,id,"original");err!=nil{t.Fatal(err)}
 if _,err:=s.DB.Exec("CREATE TRIGGER reject_jobs BEFORE INSERT ON jobs FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'injected queue failure'");err!=nil{t.Fatal(err)}
 if _,_,err:=s.Submit(context.Background(),student,id,"replacement");err==nil{t.Fatal("expected failure")}
 sub,err:=s.GetMySubmission(context.Background(),student,id);if err!=nil{t.Fatal(err)}
 if sub.Content!="original"{t.Fatalf("failed transaction overwrote answer: %q",sub.Content)}
}

func TestSubmissionAuthorization(t *testing.T) {
 s,student,id:=fixture(t)
 sub,_,err:=s.Submit(context.Background(),student,id,"answer");if err!=nil{t.Fatal(err)}
 other:=auth.Session{UserID:3,ClassID:2,Role:"student"}
 for _,target:=range []int64{id,999999}{if _,_,err:=s.Submit(context.Background(),other,target,"attack");err!=ErrNotFound{t.Fatal(fmt.Sprintf("cross-class or missing assignment: %v",err))}}
 if _,err:=s.GetSubmission(context.Background(),other,sub.ID);err!=ErrNotFound{t.Fatalf("cross-class submission: %v",err)}
}
